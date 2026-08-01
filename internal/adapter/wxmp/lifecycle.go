package wxmp

import (
	"context"
	"encoding/json"
	"time"

	"github.com/rs/zerolog"
	"gorm.io/gorm"

	"wx_channel/internal/adapterctx"
	"wx_channel/internal/database/model"
	"wx_channel/internal/download/registry"
	"wx_channel/internal/events"
	"wx_channel/internal/pipeline"
)

// RegisterLifecycleHooks subscribes to download lifecycle events and triggers
// the post-processing pipeline for wxmp tasks.
func RegisterLifecycleHooks(ctx adapterctx.AdapterContext) {
	if ctx.Bus == nil || ctx.DB == nil {
		return
	}
	logger := &ctx.Logger
	basePath := ctx.BasePath

	ctx.Bus.Subscribe(events.TypeDownloadTaskFinished, func(e events.Event) {
		ev, ok := e.(events.DownloadTaskFinished)
		if !ok {
			return
		}
		onDownloadFinished(ctx.DB, logger, basePath, ev.TaskID)
	})
}

// onDownloadFinished loads task and content data, populates the pipeline context,
// and runs the platform's post-processing pipeline.
func onDownloadFinished(db *gorm.DB, logger *zerolog.Logger, basePath string, taskID int) {
	// 1. Load task from DB
	var task model.DownloadTaskV1
	if err := db.Where("id = ?", taskID).First(&task).Error; err != nil {
		logger.Warn().Err(err).Int("task_id", taskID).Msg("postprocess: load task failed")
		return
	}

	// 2. Verify this is a wxmp task
	var meta struct {
		Platform   string `json:"platform"`
		ExternalID string `json:"external_id"`
		BizType    int    `json:"biz_type"`
	}
	if err := json.Unmarshal([]byte(task.MetadataJSON), &meta); err != nil || meta.Platform != PlatformID {
		return
	}

	// 3. Check if handler implements PostProcessor
	h := registry.Get(PlatformID)
	if h == nil {
		return
	}
	pp, ok := h.(registry.PostProcessor)
	if !ok {
		return
	}

	// 4. Load ContentArticle by content ID to get HTML
	contentID := BuildContentID(meta.ExternalID)
	var article model.ContentArticle
	if err := db.Where("id = ?", contentID).First(&article).Error; err != nil {
		logger.Warn().Err(err).Str("content_id", contentID).Msg("postprocess: load ContentArticle failed")
		return
	}

	if article.HTML == "" {
		logger.Info().Int("task_id", taskID).Msg("postprocess: ContentArticle HTML is empty, skipping")
		return
	}

	// 5. Build pipeline context
	pc := pipeline.NewContext()
	pc.Values["content_html"] = article.HTML
	pc.Values["save_path"] = basePath
	pc.Values["task_id"] = taskID
	pc.Values["task_name"] = task.Name
	pc.Values["biz_type"] = meta.BizType
	pc.Values["db"] = db

	// 6. Build and run pipeline
	p := pp.PostProcessPipeline(pc)
	p.OnEvent = func(evt pipeline.Event) {
		switch evt.Kind {
		case pipeline.EventNodeError:
			logger.Error().
				Str("pipeline", evt.Pipeline).
				Str("node", evt.NodeID).
				Err(evt.Error).
				Int("task_id", taskID).
				Msg("postprocess: pipeline node error")
		case pipeline.EventPipelineDone:
			logger.Info().
				Str("pipeline", evt.Pipeline).
				Int("task_id", taskID).
				Msg("postprocess: pipeline done")
		}
	}

	logger.Info().Int("task_id", taskID).Msg("postprocess: starting pipeline")

	ctx := context.Background()
	if result, err := p.Run(ctx, pc); err != nil {
		logger.Error().Err(err).Int("task_id", taskID).Msg("postprocess: pipeline failed")
		markTaskFailed(db, logger, taskID, err)
	} else if result != nil {
		logger.Info().Int("task_id", taskID).Dur("duration", result.Duration).Msg("postprocess: pipeline completed")
	}
}

// markTaskFailed 将任务标记为失败并写入错误信息到数据库。
func markTaskFailed(db *gorm.DB, logger *zerolog.Logger, taskID int, err error) {
	now := time.Now().UnixMilli()
	if updateErr := db.Model(&model.DownloadTaskV1{}).Where("id = ?", taskID).
		Updates(map[string]any{
			"status":        model.TaskStatusFailed,
			"error_message": err.Error(),
			"updated_at":    now,
		}).Error; updateErr != nil {
		logger.Warn().Err(updateErr).Int("task_id", taskID).Msg("postprocess: 回写失败状态到数据库失败")
	} else {
		logger.Info().Int("task_id", taskID).Int("status", model.TaskStatusFailed).Msg("postprocess: 任务已标记为失败")
	}
}
