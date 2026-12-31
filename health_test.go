package memory_storage

import (
	"context"
	"testing"

	"github.com/storage-lock/go-storage"
)

// Health 是 v0.4.0 新接线的能力（P1-4）：内存存储无外部依赖，健康检查只验证内部状态。
func TestMemoryStorage_Health(t *testing.T) {
	s := NewMemoryStorage()
	if err := s.Health(context.Background()); err != nil {
		t.Fatalf("新构造的内存存储 Health 应返回 nil，实际 %v", err)
	}
	// 健康检查是只读的：不应往 map 里写任何东西，也不应改动已有锁记录。
	_ = s.CreateWithVersion(context.Background(), "health-probe", 1, &storage.LockInformation{LockId: "health-probe", Version: 1, LockCount: 1, OwnerId: "tester"})
	if err := s.Health(context.Background()); err != nil {
		t.Fatalf("已有锁记录时 Health 仍应返回 nil，实际 %v", err)
	}
	if v, ok := s.storageMap["health-probe"]; !ok || v.Version != 1 {
		t.Fatalf("Health 不应改动已有记录，实际 %+v", v)
	}
}

func TestMemoryStorage_Health_NilMap(t *testing.T) {
	// 零值构造（没走 NewMemoryStorage）的 map 是 nil，Health 必须报错而不是 panic。
	s := &MemoryStorage{}
	if err := s.Health(context.Background()); err == nil {
		t.Fatal("storageMap 为 nil 时 Health 应返回错误")
	}
}

func TestMemoryStorage_Health_ContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := NewMemoryStorage()
	if err := s.Health(ctx); err == nil {
		t.Fatal("ctx 已取消时 Health 应返回错误")
	}
}
