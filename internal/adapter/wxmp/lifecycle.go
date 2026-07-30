package wxmp

import (
	"context"
	"encoding/json"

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

	ctx.Bus.Subscribe(events.TypeDownloadTaskFinished, func(e events.Event) {
		ev, ok := e.(events.DownloadTaskFinished)
		if !ok {
			return
		}
		onDownloadFinished(ctx.DB, logger, ev.TaskID)
	})
}

// onDownloadFinished loads task and content data, populates the pipeline context,
// and runs the platform's post-processing pipeline.
func onDownloadFinished(db *gorm.DB, logger *zerolog.Logger, taskID int) {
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

	// 4. Load ContentArticle by content ID to get ContentHTML
	contentID := BuildContentID(meta.ExternalID)
	var article model.ContentArticle
	if err := db.Where("content_id = ?", contentID).First(&article).Error; err != nil {
		logger.Warn().Err(err).Str("content_id", contentID).Msg("postprocess: load ContentArticle failed")
		return
	}

	if article.ContentHTML == "" {
		logger.Info().Int("task_id", taskID).Msg("postprocess: ContentHTML is empty, skipping")
		return
	}

	// 5. Build pipeline context
	pc := pipeline.NewContext()
	pc.Values["content_html"] = article.ContentHTML
	pc.Values["save_path"] = task.SavePath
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
	} else if result != nil {
		logger.Info().Int("task_id", taskID).Dur("duration", result.Duration).Msg("postprocess: pipeline completed")
	}
}
