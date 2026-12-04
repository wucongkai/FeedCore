package infrainteraction

import (
	domaininteraction "FeedCore/internal/domain/interaction"
	domainvideo "FeedCore/internal/domain/video"
	infravideo "FeedCore/internal/infra/persistence/video"
	"context"
	"fmt"
	"math/rand"
	"os"
	"sync"
	"testing"
	"time"

	gormmysql "gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 这些测试需要真实 MySQL（InnoDB 的间隙锁行为无法用内存或 SQLite 模拟）。
// 设置 FEEDCORE_TEST_MYSQL_DSN 后运行，例如：
//
//	FEEDCORE_TEST_MYSQL_DSN='root:pwd@tcp(127.0.0.1:3306)/feedcore_test?parseTime=true&loc=Local' go test ./internal/infra/persistence/interaction/
//
// 测试只写入新建的视频和远大于现有值的用户 ID，不会修改已有数据。
func openTestMySQL(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("FEEDCORE_TEST_MYSQL_DSN")
	if dsn == "" {
		t.Skip("FEEDCORE_TEST_MYSQL_DSN not set; skipping MySQL integration test")
	}
	db, err := gorm.Open(gormmysql.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open mysql: %v", err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatalf("sql db: %v", err)
	}
	sqlDB.SetMaxOpenConns(64)
	sqlDB.SetMaxIdleConns(64)
	t.Cleanup(func() { _ = sqlDB.Close() })

	if err := db.AutoMigrate(&infravideo.VideoModel{}, &infravideo.VideoStatModel{}, &ActionModel{}); err != nil {
		t.Fatalf("auto migrate: %v", err)
	}
	return db
}

// createPublishedVideos 新建若干已发布视频及其统计行，返回视频 ID。
func createPublishedVideos(t *testing.T, db *gorm.DB, n int) []int64 {
	t.Helper()
	now := time.Now()
	ids := make([]int64, 0, n)
	for i := 0; i < n; i++ {
		video := infravideo.VideoModel{
			AuthorID:    1,
			Title:       fmt.Sprintf("deadlock-test-%d", i),
			MediaURL:    "https://example.com/v.mp4",
			CoverURL:    "https://example.com/c.jpg",
			Status:      domainvideo.StatusPublished,
			PublishedAt: &now,
		}
		if err := db.Create(&video).Error; err != nil {
			t.Fatalf("create video: %v", err)
		}
		if err := db.Create(&infravideo.VideoStatModel{VideoID: video.ID}).Error; err != nil {
			t.Fatalf("create video stat: %v", err)
		}
		ids = append(ids, video.ID)
	}
	return ids
}

// freshUserIDBase 返回比表中所有 user_id 都大的起点，模拟“新注册用户”：
// 他们的 (user_id, video_id, action_type) 全部落在唯一索引末尾的同一个间隙里，
// 这正是旧实现最容易死锁的场景。
func freshUserIDBase(t *testing.T, db *gorm.DB) int64 {
	t.Helper()
	var maxID int64
	if err := db.Model(&ActionModel{}).Select("COALESCE(MAX(user_id), 0)").Scan(&maxID).Error; err != nil {
		t.Fatalf("max user id: %v", err)
	}
	return maxID + 1_000_000
}

// assertStatsMatchActions 校验 video_stat 计数与 interaction_action 中生效记录数一致。
func assertStatsMatchActions(t *testing.T, db *gorm.DB, videoIDs []int64) {
	t.Helper()
	for _, videoID := range videoIDs {
		var stat infravideo.VideoStatModel
		if err := db.Where("video_id = ?", videoID).Take(&stat).Error; err != nil {
			t.Fatalf("load stat %d: %v", videoID, err)
		}
		for _, actionType := range []string{domaininteraction.ActionTypeLike, domaininteraction.ActionTypeFavorite} {
			var active int64
			if err := db.Model(&ActionModel{}).
				Where("video_id = ? AND action_type = ? AND status = ?", videoID, actionType, domaininteraction.ActionStatusActive).
				Count(&active).Error; err != nil {
				t.Fatalf("count actions: %v", err)
			}
			got := stat.LikeCount
			if actionType == domaininteraction.ActionTypeFavorite {
				got = stat.FavoriteCount
			}
			if int64(got) != active {
				t.Errorf("video %d %s: video_stat=%d, active actions=%d", videoID, actionType, got, active)
			}
		}
	}
}

// TestSetActionConcurrentNewKeysNoDeadlock 并发地让一批新用户点赞/收藏/取消不同视频。
// 关闭事务重试（txAttempts=1），确保验证的是加锁方式本身不会死锁，而不是被重试掩盖。
func TestSetActionConcurrentNewKeysNoDeadlock(t *testing.T) {
	db := openTestMySQL(t)
	videoIDs := createPublishedVideos(t, db, 16)
	userBase := freshUserIDBase(t, db)

	repo := New(db)
	repo.txAttempts = 1

	const workers = 24
	const opsPerWorker = 60
	ctx := context.Background()
	errCh := make(chan error, workers*opsPerWorker)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(w int) {
			defer wg.Done()
			rnd := rand.New(rand.NewSource(int64(w) + time.Now().UnixNano()))
			for i := 0; i < opsPerWorker; i++ {
				userID := userBase + int64(rnd.Intn(workers*2))
				videoID := videoIDs[rnd.Intn(len(videoIDs))]
				actionType := domaininteraction.ActionTypeLike
				if rnd.Intn(2) == 0 {
					actionType = domaininteraction.ActionTypeFavorite
				}
				active := rnd.Intn(100) < 75
				key := fmt.Sprintf("w%d-%d", w, i)
				if _, _, _, err := repo.SetAction(ctx, userID, videoID, actionType, active, key); err != nil {
					errCh <- err
				}
			}
		}(w)
	}
	wg.Wait()
	close(errCh)

	failures := 0
	var first error
	for err := range errCh {
		if first == nil {
			first = err
		}
		failures++
	}
	if failures > 0 {
		t.Fatalf("%d/%d SetAction calls failed, first error: %v", failures, workers*opsPerWorker, first)
	}
	assertStatsMatchActions(t, db, videoIDs)
}

// TestSetActionIdempotencySemantics 校验状态切换、计数增量和幂等键行为。
func TestSetActionIdempotencySemantics(t *testing.T) {
	db := openTestMySQL(t)
	videoIDs := createPublishedVideos(t, db, 1)
	videoID := videoIDs[0]
	userID := freshUserIDBase(t, db)
	repo := New(db)
	ctx := context.Background()

	type step struct {
		name       string
		userID     int64
		actionType string
		active     bool
		key        string
		wantActive bool
		wantCount  int
		wantDelta  int
	}
	like, fav := domaininteraction.ActionTypeLike, domaininteraction.ActionTypeFavorite
	steps := []step{
		{"first like", userID, like, true, "k1", true, 1, 1},
		{"retry same key", userID, like, true, "k1", true, 1, 0},
		{"like again new key", userID, like, true, "k2", true, 1, 0},
		{"unlike", userID, like, false, "k3", false, 0, -1},
		{"retry unlike", userID, like, false, "k3", false, 0, 0},
		{"unlike again", userID, like, false, "k4", false, 0, 0},
		{"re-like", userID, like, true, "k5", true, 1, 1},
		{"second user likes", userID + 1, like, true, "k1", true, 2, 1},
		{"first-ever action is a cancel", userID + 2, fav, false, "c1", false, 0, 0},
		{"put with cancel's key is a replay", userID + 2, fav, true, "c1", false, 0, 0},
		{"favorite without key", userID + 2, fav, true, "", true, 1, 1},
		{"repeat favorite without key", userID + 2, fav, true, "", true, 1, 0},
	}
	for _, s := range steps {
		action, count, delta, err := repo.SetAction(ctx, s.userID, videoID, s.actionType, s.active, s.key)
		if err != nil {
			t.Fatalf("%s: unexpected error: %v", s.name, err)
		}
		if action.Active() != s.wantActive || count != s.wantCount || delta != s.wantDelta {
			t.Fatalf("%s: got active=%v count=%d delta=%d, want active=%v count=%d delta=%d",
				s.name, action.Active(), count, delta, s.wantActive, s.wantCount, s.wantDelta)
		}
	}

	var rows int64
	if err := db.Model(&ActionModel{}).Where("video_id = ?", videoID).Count(&rows).Error; err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if rows != 3 {
		t.Fatalf("expected one action row per (user, video, type) = 3, got %d", rows)
	}
	assertStatsMatchActions(t, db, videoIDs)

	if _, _, _, err := repo.SetAction(ctx, userID, videoID+1_000_000, like, true, "x"); err != domaininteraction.ErrVideoNotFound {
		t.Fatalf("missing video: got %v, want ErrVideoNotFound", err)
	}
}
