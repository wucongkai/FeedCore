package infrainteraction

import (
	"context"
	"errors"
	"math/rand"
	"time"

	"github.com/go-sql-driver/mysql"
)

const (
	// defaultTxAttempts 是互动写事务的最大执行次数（含首次）。
	defaultTxAttempts = 3
	// txRetryBaseBackoff 是重试前的基础等待时间，按次数线性增长并叠加随机抖动。
	txRetryBaseBackoff = 5 * time.Millisecond

	mysqlErrLockWaitTimeout = 1205
	mysqlErrDeadlock        = 1213
)

// errActionRowMissing 表示刚确保存在的行为记录在加锁时消失，属于数据被外部删除的异常情况。
var errActionRowMissing = errors.New("interaction action row disappeared inside transaction")

// isRetryableTxError 判断错误是否为可整体重试的事务冲突：
// 1213 死锁时 InnoDB 已回滚整个事务；1205 锁等待超时由外层 Transaction 回滚，二者重放都是安全的。
func isRetryableTxError(err error) bool {
	var mysqlErr *mysql.MySQLError
	if !errors.As(err, &mysqlErr) {
		return false
	}
	return mysqlErr.Number == mysqlErrDeadlock || mysqlErr.Number == mysqlErrLockWaitTimeout
}

// withTxRetry 执行 fn，遇到可重试的事务冲突时最多重试到 attempts 次，期间尊重 ctx 取消。
// fn 必须是一个完整的事务：每次重试都从头开始，不依赖上一次尝试的任何状态。
func withTxRetry(ctx context.Context, attempts int, fn func() error) error {
	if attempts < 1 {
		attempts = 1
	}
	var err error
	for attempt := 1; attempt <= attempts; attempt++ {
		err = fn()
		if err == nil || !isRetryableTxError(err) || attempt == attempts {
			return err
		}

		backoff := time.Duration(attempt)*txRetryBaseBackoff + time.Duration(rand.Int63n(int64(txRetryBaseBackoff)))
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return err
		case <-timer.C:
		}
	}
	return err
}
