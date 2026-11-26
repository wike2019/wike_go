package monitor

import (
	"context"
	"errors"
)

// ErrNoStore 表示未配置时序库，查询改用内存中的近期数据
var ErrNoStore = errors.New("未配置时序数据库")

// Store 为时序数据的持久化存储
type Store interface {
	Name() string
	// Init 建库建表，失败时写入器会定期重试
	Init(ctx context.Context) error
	Write(ctx context.Context, host string, snaps []Snapshot) error
	Query(ctx context.Context, q Query) ([]Series, error)
	Close() error
}

// NoopStore 丢弃全部数据，用于关闭持久化或测试
type NoopStore struct{}

func (NoopStore) Name() string                                    { return "memory" }
func (NoopStore) Init(context.Context) error                      { return nil }
func (NoopStore) Write(context.Context, string, []Snapshot) error { return nil }
func (NoopStore) Query(context.Context, Query) ([]Series, error)  { return nil, ErrNoStore }
func (NoopStore) Close() error                                    { return nil }
