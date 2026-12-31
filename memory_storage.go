package memory_storage

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/golang-infrastructure/go-iterator"
	"github.com/storage-lock/go-storage"
	storage_lock "github.com/storage-lock/go-storage-lock"
	"sync"
	"time"
)

// ------------------------------------------------ ---------------------------------------------------------------------

// MemoryStorage 把锁存储在内存中，可以借助这个实现进程级别的锁，算是对内部的锁的一个扩展，但是似乎作用不是很大，仅仅是为了丰富实现...
// 也可以认为这个Storage是一个实现的样例，其它的存储引擎的实现可以参考此实现的逻辑
type MemoryStorage struct {

	// 实际存储锁的map
	storageMap map[string]*MemoryStorageValue

	// 用于线程安全的操作
	storageLock sync.RWMutex
}

var _ storage.Storage = &MemoryStorage{}
var _ storage.HealthCheckable = &MemoryStorage{}

func NewMemoryStorage() *MemoryStorage {
	return &MemoryStorage{
		storageMap:  make(map[string]*MemoryStorageValue),
		storageLock: sync.RWMutex{},
	}
}

func (x *MemoryStorage) GetName() string {
	return "memory-storage"
}

// Capabilities 声明内存存储支持的能力
// 内存存储通过 sync.RWMutex 保护的原子操作支持 CAS，
// 使用本地 time.Now() 作为时间源（单进程内时间天然一致，但不适用于跨进程场景）
func (x *MemoryStorage) Capabilities() []storage.StorageCapability {
	return []storage.StorageCapability{
		storage.CapabilityCAS,
		storage.CapabilityReliableTime,
		storage.CapabilityAtomicDelete,
		storage.CapabilityWatch,
		storage.CapabilityAtomicBatch,
	}
}

func (x *MemoryStorage) Watch(ctx context.Context, lockId string) (<-chan *storage.LockInformation, error) {
	return storage.NewPollingLockWatcher(x, 500*time.Millisecond).Watch(ctx, lockId)
}

func (x *MemoryStorage) Init(ctx context.Context) error {
	// 没有要初始化的，在创建的时候就初始化了
	return nil
}

func (x *MemoryStorage) Get(ctx context.Context, lockId string) (string, error) {
	x.storageLock.RLock()
	defer x.storageLock.RUnlock()

	value, exists := x.storageMap[lockId]
	if !exists {
		return "", storage_lock.ErrLockNotFound
	} else {
		return value.LockInformationJsonString, nil
	}
}

func (x *MemoryStorage) UpdateWithVersion(ctx context.Context, lockId string, exceptedVersion, newVersion storage.Version, lockInformation *storage.LockInformation) error {
	x.storageLock.Lock()
	defer x.storageLock.Unlock()

	// 被更新的锁必须已经存在，否则无法更新
	// 注意：映射为 ErrVersionMiss 而不是 ErrLockNotFound——core 的 lockExpired/rlockReclaim
	// 等抢占路径只把 ErrVersionMiss 当作"CAS 失败，可重试"，其它错误会被当作硬错误直接返回。
	// 若真正的持有者恰好在这中间 DeleteWithVersion 真删了记录（与本次抢占竞态），
	// "记录不存在"和"版本不匹配"对调用方而言是同一件事：期望的前提已经不成立，应该重试。
	oldValue, exists := x.storageMap[lockId]
	if !exists {
		return storage_lock.ErrVersionMiss
	}

	// 乐观锁的版本必须能够对应得上，否则拒绝更新
	if oldValue.Version != exceptedVersion {
		return storage_lock.ErrVersionMiss
	}

	// 开始更新锁的信息和版本
	oldValue.LockInformationJsonString = lockInformation.ToJsonString()
	oldValue.Version = newVersion
	return nil
}

func (x *MemoryStorage) CreateWithVersion(ctx context.Context, lockId string, version storage.Version, lockInformation *storage.LockInformation) error {
	x.storageLock.Lock()
	defer x.storageLock.Unlock()

	// 插入的时候之前的锁不能存在，否则认为是插入失败
	_, exists := x.storageMap[lockId]
	if exists {
		return storage_lock.ErrLockAlreadyExists
	}

	// 开始插入
	x.storageMap[lockId] = &MemoryStorageValue{
		LockId:                    lockId,
		Version:                   version,
		LockInformationJsonString: lockInformation.ToJsonString(),
	}
	return nil
}

func (x *MemoryStorage) DeleteWithVersion(ctx context.Context, lockId string, exceptedVersion storage.Version, lockInformation *storage.LockInformation) error {
	x.storageLock.Lock()
	defer x.storageLock.Unlock()

	// 被删除的锁必须已经存在，否则删除失败
	oldValue, exists := x.storageMap[lockId]
	if !exists {
		return storage_lock.ErrLockNotFound
	}

	// 期望的版本号必须相等，否则无法删除
	if oldValue.Version != exceptedVersion {
		return storage_lock.ErrVersionMiss
	}

	// 开始删除
	delete(x.storageMap, lockId)

	return nil
}

func (x *MemoryStorage) GetTime(ctx context.Context) (time.Time, error) {
	// 因为是单机的内存存储，所以直接返回当前机器的时间
	return time.Now(), nil
}

func (x *MemoryStorage) Close(ctx context.Context) error {
	return nil
}

func (x *MemoryStorage) List(ctx context.Context) (iterator.Iterator[*storage.LockInformation], error) {
	// 漏洞修复：原遍历 x.storageMap 未持锁，与并发的 Create/Update/Delete（持写锁改 map）触发
	// Go 运行时 fatal error: concurrent map read and map write（不可 recover，进程崩溃）。
	// 持读锁拷贝到 slice 后再返回迭代器，遍历期间锁保护 map。
	x.storageLock.RLock()
	slice := make([]*storage.LockInformation, 0, len(x.storageMap))
	for _, lock := range x.storageMap {
		info := &storage.LockInformation{}
		err := json.Unmarshal([]byte(lock.LockInformationJsonString), &info)
		if err != nil {
			x.storageLock.RUnlock()
			return nil, err
		}
		slice = append(slice, info)
	}
	x.storageLock.RUnlock()
	return iterator.FromSlice(slice), nil
}

// CompareAndSwapBatch 在同一把互斥锁里检查并写入全部 key。
// 先完整检查，再写入；任一条件失败时 map 保持调用前的内容。
func (x *MemoryStorage) CompareAndSwapBatch(ctx context.Context, ops []storage.CASOp) error {
	if len(ops) == 0 {
		return nil
	}
	x.storageLock.Lock()
	defer x.storageLock.Unlock()
	seen := make(map[string]struct{}, len(ops))
	for _, op := range ops {
		if op.LockID == "" || op.Information == nil || op.NewVersion == 0 {
			return storage_lock.ErrInvalidOptions
		}
		if _, dup := seen[op.LockID]; dup {
			return storage_lock.ErrInvalidOptions
		}
		seen[op.LockID] = struct{}{}
		current, exists := x.storageMap[op.LockID]
		if op.ExpectedVersion == 0 {
			if exists {
				return storage_lock.ErrLockAlreadyExists
			}
			continue
		}
		if !exists || current.Version != op.ExpectedVersion {
			return storage_lock.ErrVersionMiss
		}
	}
	for _, op := range ops {
		x.storageMap[op.LockID] = &MemoryStorageValue{
			LockId:                    op.LockID,
			Version:                   op.NewVersion,
			LockInformationJsonString: op.Information.ToJsonString(),
		}
	}
	return nil
}

// Health 实现 storage.HealthCheckable：内存存储没有外部依赖，只要进程活着就一定可用，
// 这里额外验证内部 map 未被破坏（为 nil 说明构造函数没走 NewMemoryStorage）。
func (x *MemoryStorage) Health(ctx context.Context) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	x.storageLock.RLock()
	defer x.storageLock.RUnlock()
	if x.storageMap == nil {
		return fmt.Errorf("memory storage map is nil (not created via NewMemoryStorage)")
	}
	return nil
}


// ------------------------------------------------ ---------------------------------------------------------------------

// MemoryStorageValue 锁在内存中的实际存储结构
type MemoryStorageValue struct {

	// 存储的是哪个锁的信息
	LockId string

	// 锁的版本号是多少
	Version storage.Version

	// 锁的信息序列化为JSON字符串存储在这个字段
	LockInformationJsonString string
}

// ------------------------------------------------ ---------------------------------------------------------------------
