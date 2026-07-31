package database

import (
	"path/filepath"
	"testing"

	"github.com/glebarez/sqlite"
	velodatabase "github.com/ltaoo/velo/database"
	"gorm.io/gorm"

	"wx_channel/internal/database/model"
)

func TestInitialMigrationCreatesDownloadTaskV1PlatformColumns(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "migration.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	migrator := velodatabase.NewMigrator(&velodatabase.DBConfig{
		Type: velodatabase.DBTypeSQLite,
		Path: dbPath,
	}, &Migrations)
	if err := migrator.MigrateTo(db, 1); err != nil {
		t.Fatalf("apply initial migration: %v", err)
	}

	contentID := "wxchannels:content-1"
	task := model.DownloadTaskV1{
		ContentId:  &contentID,
		Name:       "测试视频",
		PlatformId: "wxchannels",
		UniqueID:   "content-1",
		Status:     model.TaskStatusWaiting,
		SavePath:   "/downloads",
	}
	if err := db.Create(&task).Error; err != nil {
		t.Fatalf("create download task: %v", err)
	}

	var persisted model.DownloadTaskV1
	if err := db.First(&persisted, task.Id).Error; err != nil {
		t.Fatalf("load download task: %v", err)
	}
	if persisted.PlatformId != "wxchannels" {
		t.Fatalf("platform id = %q, want %q", persisted.PlatformId, "wxchannels")
	}
	if persisted.UniqueID != "content-1" {
		t.Fatalf("unique id = %q, want %q", persisted.UniqueID, "content-1")
	}

	video := model.ContentVideo{
		Id:          contentID,
		Duration:    9,
		Width:       1080,
		Height:      2128,
		CoverWidth:  "1080",
		CoverHeight: "2128",
		Size:        9613487,
		PlayTimes:   12,
	}
	if err := db.Save(&video).Error; err != nil {
		t.Fatalf("save content video: %v", err)
	}

	var persistedVideo model.ContentVideo
	if err := db.First(&persistedVideo, "id = ?", contentID).Error; err != nil {
		t.Fatalf("load content video: %v", err)
	}
	if persistedVideo.CoverWidth != "1080" || persistedVideo.CoverHeight != "2128" {
		t.Fatalf("cover size = (%q, %q), want (%q, %q)",
			persistedVideo.CoverWidth,
			persistedVideo.CoverHeight,
			"1080",
			"2128",
		)
	}
	if persistedVideo.Size != 9613487 {
		t.Fatalf("size = %d, want %d", persistedVideo.Size, int64(9613487))
	}
	if persistedVideo.PlayTimes != 12 {
		t.Fatalf("play times = %d, want %d", persistedVideo.PlayTimes, int64(12))
	}
}

func TestContentAccountBackfillMigrationOnlyLinksUniqueTimestampMatches(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "migration.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	migrator := velodatabase.NewMigrator(&velodatabase.DBConfig{
		Type: velodatabase.DBTypeSQLite,
		Path: dbPath,
	}, &Migrations)
	if err := migrator.MigrateTo(db, 1); err != nil {
		t.Fatalf("apply initial migration: %v", err)
	}

	contents := []model.Content{
		{
			Id:          "wxchannels:unique-content",
			PlatformId:  "wxchannels",
			ContentType: "video",
			ExternalId:  "unique-content",
			Title:       "唯一匹配内容",
			Timestamps:  model.Timestamps{CreatedAt: 1000, UpdatedAt: 1000},
		},
		{
			Id:          "wxchannels:ambiguous-content",
			PlatformId:  "wxchannels",
			ContentType: "video",
			ExternalId:  "ambiguous-content",
			Title:       "歧义内容",
			Timestamps:  model.Timestamps{CreatedAt: 2000, UpdatedAt: 2000},
		},
	}
	for i := range contents {
		if err := db.Create(&contents[i]).Error; err != nil {
			t.Fatalf("create content %q: %v", contents[i].Id, err)
		}
	}

	accounts := []model.Account{
		{
			Id:         "wxchannels:unique-account",
			PlatformId: "wxchannels",
			ExternalId: "unique-account",
			Nickname:   "唯一匹配账号",
			Timestamps: model.Timestamps{CreatedAt: 1000, UpdatedAt: 1000},
		},
		{
			Id:         "wxchannels:ambiguous-account-1",
			PlatformId: "wxchannels",
			ExternalId: "ambiguous-account-1",
			Nickname:   "歧义账号一",
			Timestamps: model.Timestamps{CreatedAt: 2000, UpdatedAt: 2000},
		},
		{
			Id:         "wxchannels:ambiguous-account-2",
			PlatformId: "wxchannels",
			ExternalId: "ambiguous-account-2",
			Nickname:   "歧义账号二",
			Timestamps: model.Timestamps{CreatedAt: 2000, UpdatedAt: 2000},
		},
	}
	for i := range accounts {
		if err := db.Create(&accounts[i]).Error; err != nil {
			t.Fatalf("create account %q: %v", accounts[i].Id, err)
		}
	}

	if err := migrator.MigrateTo(db, 2); err != nil {
		t.Fatalf("apply content-account backfill migration: %v", err)
	}

	var links []model.ContentAccount
	if err := db.Order("content_id, account_id").Find(&links).Error; err != nil {
		t.Fatalf("list content-account links: %v", err)
	}
	if len(links) != 1 {
		t.Fatalf("content-account link count = %d, want 1: %#v", len(links), links)
	}
	if links[0].ContentId != "wxchannels:unique-content" {
		t.Fatalf("content id = %q, want %q", links[0].ContentId, "wxchannels:unique-content")
	}
	if links[0].AccountId != "wxchannels:unique-account" {
		t.Fatalf("account id = %q, want %q", links[0].AccountId, "wxchannels:unique-account")
	}
	if links[0].Role != "owner" {
		t.Fatalf("role = %q, want %q", links[0].Role, "owner")
	}
	if links[0].CreatedAt != 1000 {
		t.Fatalf("created at = %d, want %d", links[0].CreatedAt, int64(1000))
	}
}
