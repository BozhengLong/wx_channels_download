package api

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"github.com/rs/zerolog"
	"gorm.io/gorm"

	wxchannels "wx_channel/internal/adapter/wxchannels"
	wxmp "wx_channel/internal/adapter/wxmp"
	"wx_channel/internal/database/model"
	"wx_channel/internal/pipeline"
	"wx_channel/pkg/hermes"
)

// PlatformPostprocessor dispatches postprocessing to platform-specific logic.
type PlatformPostprocessor struct {
	db       *gorm.DB
	logger   zerolog.Logger
	basePath string
}

// NewPlatformPostprocessor creates a composite postprocessor that routes
// postprocessing to the correct adapter based on the platform in metadata.
func NewPlatformPostprocessor(db *gorm.DB, logger zerolog.Logger, basePath string) *PlatformPostprocessor {
	return &PlatformPostprocessor{db: db, logger: logger, basePath: basePath}
}

func (pp *PlatformPostprocessor) log(msg string, args ...interface{}) {
	pp.logger.Info().Msg(fmt.Sprintf(msg, args...))
}

// Process implements hermes.Postprocessor.
func (pp *PlatformPostprocessor) Process(ctx context.Context, info *hermes.PostprocessInfo) error {
	// Read platform from Metadata (not Config — platform is stored in task MetadataJSON)
	platform, _ := info.Metadata["platform"].(string)
	pp.log("Postprocessor.Process: task_id=%d platform=%q resources=%d",
		info.TaskID, platform, len(info.Resources))

	switch platform {
	case "wxchannels":
		return pp.processWxChannels(ctx, info)
	case "wxmp":
		return pp.processWxMP(ctx, info)
	default:
		pp.log("Postprocessor.Process: task_id=%d no handler for platform=%q, skipping",
			info.TaskID, platform)
		return nil
	}
}

// processWxChannels handles wxchannels postprocessing: decrypt → optional convert_mp3.
func (pp *PlatformPostprocessor) processWxChannels(ctx context.Context, info *hermes.PostprocessInfo) error {
	pp.log("Postprocessor.wxchannels: task_id=%d processing %d resources", info.TaskID, len(info.Resources))

	for i := range info.Resources {
		r := &info.Resources[i]
		pp.log("Postprocessor.wxchannels: task_id=%d resource[%d] id=%d name=%q resourceType=%q extra=%v",
			info.TaskID, i, r.ID, r.Name, r.ResourceType, r.Extra)

		if r.ResourceType == "STREAM" {
			pp.log("Postprocessor.wxchannels: task_id=%d resource[%d] is STREAM, converting...", info.TaskID, i)
			if err := pp.processStream(ctx, r); err != nil {
				return err
			}
			continue
		}

		// Check if resource has a decode key
		decodeKey := r.Extra["decode_key"]
		if decodeKey == "" {
			pp.log("Postprocessor.wxchannels: task_id=%d resource[%d] no decode_key, skipping decrypt",
				info.TaskID, i)
			continue
		}

		pp.log("Postprocessor.wxchannels: task_id=%d resource[%d] decrypting file=%q decode_key=%s",
			info.TaskID, i, r.FilePath, decodeKey)

		// Run decrypt
		pc := pipeline.NewContext()
		pc.Values["input_file"] = r.FilePath
		pc.Values["decode_key"] = decodeKey

		p := pipeline.NewBuilder("wxchannels_postprocess").
			Add("decrypt", wxchannels.DecryptNode).
			Build()

		if _, err := p.Run(ctx, pc); err != nil {
			pp.log("Postprocessor.wxchannels: task_id=%d resource[%d] decrypt failed: %v",
				info.TaskID, i, err)
			return err
		}
		pp.log("Postprocessor.wxchannels: task_id=%d resource[%d] decrypt success", info.TaskID, i)

		// Check if mp3 conversion is needed
		suffix, _ := info.Config["suffix"].(string)
		if suffix == ".mp3" || suffix == "mp3" {
			pp.log("Postprocessor.wxchannels: task_id=%d resource[%d] converting to mp3...",
				info.TaskID, i)

			pc2 := pipeline.NewContext()
			pc2.Values["decrypted_file"] = r.FilePath

			p2 := pipeline.NewBuilder("wxchannels_convert").
				Add("convert_mp3", wxchannels.ConvertMP3Node).
				Build()

			if _, err := p2.Run(ctx, pc2); err != nil {
				pp.log("Postprocessor.wxchannels: task_id=%d resource[%d] mp3 conversion failed: %v",
					info.TaskID, i, err)
				return err
			}

			mp3File, _ := pc2.Values["mp3_file"].(string)
			if mp3File != "" {
				if r.FilePath != mp3File {
					_ = os.Remove(r.FilePath)
				}
				r.TargetExt = ".mp3"
				relPath, _ := filepath.Rel(pp.basePath, mp3File)
				if relPath != "" && !filepath.IsAbs(relPath) {
					r.Name = relPath
				} else {
					r.Name = filepath.Base(mp3File)
				}
				r.FilePath = mp3File
				pp.log("Postprocessor.wxchannels: task_id=%d resource[%d] mp3 output: %s",
					info.TaskID, i, mp3File)
			}
		}
	}

	pp.log("Postprocessor.wxchannels: task_id=%d done", info.TaskID)
	return nil
}

// processStream converts a stream resource to a playable format.
func (pp *PlatformPostprocessor) processStream(ctx context.Context, r *hermes.PostprocessResource) error {
	pp.log("Postprocessor.stream: converting file=%q", r.FilePath)

	pc := pipeline.NewContext()
	pc.Values["input_file"] = r.FilePath

	p := pipeline.NewBuilder("wxchannels_stream").
		Add("stream_convert", wxchannels.StreamConvertNode).
		Build()

	if _, err := p.Run(ctx, pc); err != nil {
		pp.log("Postprocessor.stream: conversion failed: %v", err)
		return err
	}

	mp4File, _ := pc.Values["mp4_file"].(string)
	if mp4File != "" && mp4File != r.FilePath {
		r.TargetExt = ".mp4"
		relPath, _ := filepath.Rel(pp.basePath, mp4File)
		if relPath != "" && !filepath.IsAbs(relPath) {
			r.Name = relPath
		} else {
			r.Name = filepath.Base(mp4File)
		}
		r.FilePath = mp4File
		pp.log("Postprocessor.stream: output=%s", mp4File)
	} else {
		pp.log("Postprocessor.stream: no conversion needed, keeping file=%s", r.FilePath)
	}

	return nil
}

// processWxMP handles wxmp postprocessing: assemble HTML from downloads.
func (pp *PlatformPostprocessor) processWxMP(ctx context.Context, info *hermes.PostprocessInfo) error {
	taskID := info.TaskID
	taskName := info.TaskName
	pp.log("Postprocessor.wxmp: task_id=%d task_name=%q starting", taskID, taskName)

	// Parse metadata to get biz_type and external_id
	var meta struct {
		Platform   string `json:"platform"`
		ExternalID string `json:"external_id"`
		BizType    int    `json:"biz_type"`
	}
	if info.Metadata != nil {
		if p, ok := info.Metadata["platform"].(string); ok {
			meta.Platform = p
		}
		if eid, ok := info.Metadata["external_id"].(string); ok {
			meta.ExternalID = eid
		}
		if bt, ok := info.Metadata["biz_type"].(float64); ok {
			meta.BizType = int(bt)
		}
	}
	// Fallback: parse Metadata as JSON struct
	if meta.ExternalID == "" && info.Metadata != nil {
		m, _ := json.Marshal(info.Metadata)
		json.Unmarshal(m, &meta)
	}
	pp.log("Postprocessor.wxmp: task_id=%d meta={platform=%q external_id=%q biz_type=%d}",
		taskID, meta.Platform, meta.ExternalID, meta.BizType)

	// Load ContentArticle by content ID to get HTML content
	contentID := wxmp.BuildContentID(meta.ExternalID)
	pp.log("Postprocessor.wxmp: task_id=%d looking up ContentArticle id=%s", taskID, contentID)

	var article model.ContentArticle
	if err := pp.db.Where("id = ?", contentID).First(&article).Error; err != nil {
		pp.log("Postprocessor.wxmp: task_id=%d ContentArticle not found: %v, skipping assembly",
			taskID, err)
		return nil
	}

	if article.HTML == "" {
		pp.log("Postprocessor.wxmp: task_id=%d ContentArticle found but HTML is empty, skipping",
			taskID)
		return nil
	}
	pp.log("Postprocessor.wxmp: task_id=%d ContentArticle loaded, html_len=%d",
		taskID, len(article.HTML))

	// Log resources for debugging
	for i, r := range info.Resources {
		pp.log("Postprocessor.wxmp: task_id=%d resource[%d] id=%d name=%q kind=%q filepath=%s",
			taskID, i, r.ID, r.Name, r.Kind, r.FilePath)
	}

	// Build pipeline context
	pc := pipeline.NewContext()
	pc.Values["content_html"] = article.HTML
	pc.Values["save_path"] = pp.basePath
	pc.Values["task_id"] = taskID
	pc.Values["task_name"] = taskName
	pc.Values["biz_type"] = meta.BizType
	pc.Values["db"] = pp.db
	pc.Values["logger"] = pp.logger

	// Pass the existing HTML resource's file path so AssembleHTMLNode writes there
	for _, r := range info.Resources {
		if r.Kind == "html" && r.FilePath != "" {
			pc.Values["output_file"] = r.FilePath
			pp.log("Postprocessor.wxmp: task_id=%d output_file=%q (from resource id=%d)",
				taskID, r.FilePath, r.ID)
			break
		}
	}

	p := pipeline.NewBuilder("wxmp_postprocess").
		Add("assemble_html", wxmp.AssembleHTMLNode).
		Build()

	pp.log("Postprocessor.wxmp: task_id=%d running assemble_html pipeline", taskID)
	if _, err := p.Run(ctx, pc); err != nil {
		pp.log("Postprocessor.wxmp: task_id=%d assemble_html failed: %v", taskID, err)
		return err
	}

	finalHTML, _ := pc.Values["final_html"].(string)
	if finalHTML != "" {
		pp.log("Postprocessor.wxmp: task_id=%d assembled HTML written to: %s", taskID, finalHTML)
	} else {
		pp.log("Postprocessor.wxmp: task_id=%d no final_html in pipeline context", taskID)
	}

	// Delete embedded image files from disk and DB.
	// Only delete images that were actually base64-embedded in the HTML
	// (not cover images or unused resources).
	embeddedNames, _ := pc.Values["embedded_resource_names"].(map[string]bool)
	var keptResources []hermes.PostprocessResource
	for _, r := range info.Resources {
		if r.Kind == "image" && embeddedNames[r.Name] {
			if err := os.Remove(r.FilePath); err != nil {
				pp.log("Postprocessor.wxmp: task_id=%d 删除图片文件失败 %s: %v",
					taskID, r.FilePath, err)
			} else {
				pp.log("Postprocessor.wxmp: task_id=%d 已删除嵌入图片文件: %s",
					taskID, r.FilePath)
			}
			if err := pp.db.Where("id = ? AND task_id = ?", r.ID, taskID).
				Delete(&model.DownloadResource{}).Error; err != nil {
				pp.log("Postprocessor.wxmp: task_id=%d 删除图片DB记录失败 id=%d: %v",
					taskID, r.ID, err)
			} else {
				pp.log("Postprocessor.wxmp: task_id=%d 已删除图片DB记录: id=%d",
					taskID, r.ID)
			}
			continue
		}
		keptResources = append(keptResources, r)
	}
	info.Resources = keptResources

	pp.log("Postprocessor.wxmp: task_id=%d done", taskID)
	return nil
}
