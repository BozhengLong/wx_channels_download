package wxmp

import (
	"context"
	"crypto/md5"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/PuerkitoBio/goquery"
	"gorm.io/gorm"

	"wx_channel/internal/database/model"
	"wx_channel/internal/pipeline"
)

// PostProcessPipeline 构建文章后处理管道：assemble_html → finalize
func (h *handler) PostProcessPipeline(pc *pipeline.Context) *pipeline.Pipeline {
	builder := pipeline.NewBuilder("wxmp_postprocess").
		Add("assemble_html", assembleHTMLNode).
		Add("finalize", finalizeNode)

	builder.Chain("assemble_html", "finalize")
	return builder.Build()
}

// assembleHTMLNode 解析 content HTML，将图片 URL 替换为本地下载文件名，包装为完整 HTML 文档
// 对于图集类型（biz_type=2），直接从已下载的图片资源生成图集 HTML
var assembleHTMLNode = pipeline.NewFuncNode("assemble_html", "assemble_html", func(ctx context.Context, pc *pipeline.Context) error {
	savePath, _ := pc.Values["save_path"].(string)
	if savePath == "" {
		return fmt.Errorf("缺少 save_path")
	}
	taskName, _ := pc.Values["task_name"].(string)
	if taskName == "" {
		taskName = "article"
	}
	taskID, _ := pc.Values["task_id"].(int)
	bizType, _ := pc.Values["biz_type"].(int)

	var bodyHTML string

	if bizType == 2 {
		// Album: generate gallery HTML from downloaded image resources
		db, _ := pc.Values["db"].(*gorm.DB)
		if db == nil {
			return fmt.Errorf("缺少 db")
		}

		var imageResources []model.DownloadResource
		if err := db.Where("task_id = ? AND kind = ?", taskID, "image").
			Order("merge_order ASC").Find(&imageResources).Error; err != nil {
			return fmt.Errorf("加载图片资源失败: %w", err)
		}

		var galleryBuilder strings.Builder
		contentHTML, _ := pc.Values["content_html"].(string)
		if contentHTML != "" {
			galleryBuilder.WriteString(`<div class="album_desc">`)
			galleryBuilder.WriteString(contentHTML)
			galleryBuilder.WriteString(`</div>`)
		}
		galleryBuilder.WriteString(`<div class="album_gallery">`)
		for _, res := range imageResources {
			galleryBuilder.WriteString(fmt.Sprintf(`<img src="%s" alt="">`, res.Name))
		}
		galleryBuilder.WriteString(`</div>`)
		bodyHTML = galleryBuilder.String()
	} else {
		// Article: parse content HTML, replace image URLs with local filenames
		contentHTML, _ := pc.Values["content_html"].(string)
		if contentHTML == "" {
			return fmt.Errorf("缺少 content_html")
		}
		db, _ := pc.Values["db"].(*gorm.DB)
		if db == nil {
			return fmt.Errorf("缺少 db")
		}

		// Load image resources from DB to get hermes-assigned extensions
		var imageResources []model.DownloadResource
		if err := db.Where("task_id = ? AND kind = ?", taskID, "image").
			Order("merge_order ASC").Find(&imageResources).Error; err != nil {
			return fmt.Errorf("加载图片资源失败: %w", err)
		}

		// Build map: MD5 hash → resource.Name (with hermes-assigned extension)
		md5ToName := make(map[string]string, len(imageResources))
		for _, res := range imageResources {
			base := res.Name
			if ext := filepath.Ext(res.Name); ext != "" {
				base = res.Name[:len(res.Name)-len(ext)]
			}
			md5ToName[base] = res.Name
		}

		doc, err := goquery.NewDocumentFromReader(strings.NewReader(contentHTML))
		if err != nil {
			return fmt.Errorf("解析 content HTML 失败: %w", err)
		}

		doc.Find("img").Each(func(i int, s *goquery.Selection) {
			imgURL := s.AttrOr("data-src", "")
			if imgURL == "" {
				imgURL = s.AttrOr("src", "")
			}
			imgURL = normalizeImageURL(imgURL)
			if imgURL == "" {
				return
			}

			hash := md5.Sum([]byte(imgURL))
			hashStr := hex.EncodeToString(hash[:])
			if name, ok := md5ToName[hashStr]; ok {
				dataURI := imageToDataURI(filepath.Join(savePath, name))
				if dataURI != "" {
					s.SetAttr("src", dataURI)
				} else {
					s.SetAttr("src", name)
				}
				s.RemoveAttr("data-src")
			}
		})

		bodyHTML, err = doc.Find("body").Html()
		if err != nil {
			bodyHTML = contentHTML
		}
	}

	// Wrap in full HTML document
	var fullHTML string
	if bizType == 2 {
		fullHTML = assembleAlbumFullHTML(taskName, bodyHTML)
	} else {
		fullHTML = assembleFullHTML(taskName, bodyHTML)
	}

	// Ensure output file has .html extension
	if !strings.HasSuffix(taskName, ".html") {
		taskName += ".html"
	}
	outputPath := filepath.Join(savePath, taskName)

	if err := os.MkdirAll(savePath, 0755); err != nil {
		return fmt.Errorf("创建输出目录失败: %w", err)
	}
	if err := os.WriteFile(outputPath, []byte(fullHTML), 0644); err != nil {
		return fmt.Errorf("写入 HTML 文件失败: %w", err)
	}

	pc.Values["final_html"] = outputPath
	return nil
})

// finalizeNode 更新 task 和 resource 的 name
var finalizeNode = pipeline.NewFuncNode("finalize", "finalize", func(ctx context.Context, pc *pipeline.Context) error {
	db, _ := pc.Values["db"].(*gorm.DB)
	if db == nil {
		return fmt.Errorf("缺少 db")
	}
	taskID, ok := pc.Values["task_id"].(int)
	if !ok {
		return fmt.Errorf("缺少 task_id")
	}
	finalHTML, _ := pc.Values["final_html"].(string)
	if finalHTML == "" {
		return fmt.Errorf("缺少 final_html")
	}

	// Update task name
	var task model.DownloadTaskV1
	if err := db.Where("id = ?", taskID).First(&task).Error; err == nil {
		htmlName := filepath.Base(finalHTML)
		if task.Name != htmlName {
			db.Model(&task).Update("name", htmlName)
		}
	}

	// Create an HTML resource entry for the generated HTML file
	htmlRelPath := finalHTML
	if len(finalHTML) > len(task.SavePath) && strings.HasPrefix(finalHTML, task.SavePath) {
		htmlRelPath = strings.TrimPrefix(finalHTML[len(task.SavePath):], string(filepath.Separator))
	}
	htmlResource := model.DownloadResource{
		TaskId:     taskID,
		Name:       htmlRelPath,
		Kind:       "html",
		UniqueID:   fmt.Sprintf("%d_html", taskID),
		MergeOrder: 0,
	}
	db.Create(&htmlResource)

	return nil
})

// assembleFullHTML 将 body HTML 包装为完整的独立 HTML 文档
func assembleFullHTML(title, bodyHTML string) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>`)
	b.WriteString(escapeHTMLStr(title))
	b.WriteString(`</title>
    <style>
        html { height: 100%; }
        body {
            font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
            line-height: 1.6;
            max-width: 677px;
            margin: 0 auto;
            padding: 20px;
            color: #333;
        }
        h1 { font-size: 1.8em; margin-bottom: 0.5em; }
        img { max-width: 100%; height: auto; }
    </style>
</head>
<body>`)
	b.WriteString(bodyHTML)
	b.WriteString(`</body>
</html>`)
	return b.String()
}

// imageToDataURI reads an image file and returns a base64 data URI.
// Returns empty string on any error (caller falls back to filename).
func imageToDataURI(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	mime := mimeByExtension(filepath.Ext(path))
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(data)
}

// mimeByExtension maps file extensions to MIME types.
func mimeByExtension(ext string) string {
	switch strings.ToLower(ext) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".png":
		return "image/png"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".svg":
		return "image/svg+xml"
	case ".bmp":
		return "image/bmp"
	default:
		return "image/jpeg"
	}
}

func escapeHTMLStr(s string) string {
	s = strings.ReplaceAll(s, "&", "&amp;")
	s = strings.ReplaceAll(s, "<", "&lt;")
	s = strings.ReplaceAll(s, ">", "&gt;")
	s = strings.ReplaceAll(s, "\"", "&quot;")
	return s
}

// assembleAlbumFullHTML 将图集 body HTML 包装为完整 HTML 文档，使用居中画廊布局
func assembleAlbumFullHTML(title, bodyHTML string) string {
	var b strings.Builder
	b.WriteString(`<!DOCTYPE html>
<html lang="zh-CN">
<head>
    <meta charset="UTF-8">
    <meta name="viewport" content="width=device-width, initial-scale=1.0">
    <title>`)
	b.WriteString(escapeHTMLStr(title))
	b.WriteString(`</title>
    <style>
        html { height: 100%; }
        body {
            font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, "Helvetica Neue", Arial, sans-serif;
            line-height: 1.6;
            max-width: 1024px;
            margin: 0 auto;
            padding: 20px;
            color: #333;
        }
        h1 { font-size: 1.8em; margin-bottom: 0.5em; }
        img { max-width: 100%; height: auto; display: block; margin-bottom: 20px; border-radius: 6px; }
        .album_desc { font-size: 1.1em; margin-bottom: 30px; color: #666; text-align: center; }
        .album_gallery { max-width: 677px; margin: 0 auto; }
    </style>
</head>
<body>`)
	b.WriteString(bodyHTML)
	b.WriteString(`</body>
</html>`)
	return b.String()
}
