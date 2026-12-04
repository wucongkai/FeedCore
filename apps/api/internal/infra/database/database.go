package infradatabase

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	infraconfig "FeedCore/internal/infra/config"

	_ "github.com/go-sql-driver/mysql"
)

const (
	defaultMaxOpenConns    = 50
	defaultConnMaxIdleTime = 5 * time.Minute
	defaultConnMaxLifetime = 30 * time.Minute
)

// poolSettings 是解析后的连接池参数。
type poolSettings struct {
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxIdleTime time.Duration
	ConnMaxLifetime time.Duration
}

// New 创建 MySQL 连接池，并用 Ping 提前验证配置是否可用。
func New(dbcfg infraconfig.DatabaseConfig) (*sql.DB, error) {
	settings, err := resolvePoolSettings(dbcfg)
	if err != nil {
		return nil, err
	}

	// parseTime=true 让 DATETIME/TIMESTAMP 自动映射为 time.Time。
	dsn := fmt.Sprintf(
		"%s:%s@tcp(%s:%d)/%s?charset=utf8mb4&parseTime=true&loc=Local",
		dbcfg.User,
		dbcfg.Password,
		dbcfg.Host,
		dbcfg.Port,
		dbcfg.Name,
	)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}

	// 空闲上限默认等于打开上限：并发在两者之间波动时，归还的连接会被保留复用，
	// 而不是关闭后马上重建。压测中 MaxIdle=10/MaxOpen=50 的组合会持续新建连接，
	// 最终耗尽本机临时端口（connect: can't assign requested address）。
	// 空闲连接靠 ConnMaxIdleTime 回收，低峰期连接池仍会收缩。
	db.SetMaxOpenConns(settings.MaxOpenConns)
	db.SetMaxIdleConns(settings.MaxIdleConns)
	db.SetConnMaxIdleTime(settings.ConnMaxIdleTime)
	db.SetConnMaxLifetime(settings.ConnMaxLifetime)

	if err := db.Ping(); err != nil {
		return nil, err
	}

	return db, nil
}

// resolvePoolSettings 把可选配置补齐为可直接使用的连接池参数。
func resolvePoolSettings(dbcfg infraconfig.DatabaseConfig) (poolSettings, error) {
	settings := poolSettings{
		MaxOpenConns:    dbcfg.MaxOpenConns,
		MaxIdleConns:    dbcfg.MaxIdleConns,
		ConnMaxIdleTime: defaultConnMaxIdleTime,
		ConnMaxLifetime: defaultConnMaxLifetime,
	}
	if settings.MaxOpenConns <= 0 {
		settings.MaxOpenConns = defaultMaxOpenConns
	}
	if settings.MaxIdleConns <= 0 || settings.MaxIdleConns > settings.MaxOpenConns {
		settings.MaxIdleConns = settings.MaxOpenConns
	}

	var err error
	if settings.ConnMaxIdleTime, err = parseOptionalDuration(dbcfg.ConnMaxIdleTime, defaultConnMaxIdleTime); err != nil {
		return poolSettings{}, fmt.Errorf("invalid database.conn_max_idle_time: %w", err)
	}
	if settings.ConnMaxLifetime, err = parseOptionalDuration(dbcfg.ConnMaxLifetime, defaultConnMaxLifetime); err != nil {
		return poolSettings{}, fmt.Errorf("invalid database.conn_max_lifetime: %w", err)
	}
	return settings, nil
}

func parseOptionalDuration(value string, fallback time.Duration) (time.Duration, error) {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback, nil
	}
	return time.ParseDuration(value)
}
