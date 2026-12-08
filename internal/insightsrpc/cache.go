package insightsrpc

import (
	"container/list"
	"context"
	"sync"
	"time"

	"github.com/Kirari04/your_spotify/internal/storage/storedb"
	"google.golang.org/protobuf/proto"
)

const (
	insightClockWindow = 30 * time.Second
	maxCachedInsights  = 64
	maxInsightBytes    = 16 << 20
	maxInsightRequest  = 1024
)

type insightKey struct {
	owner   int64
	view    string
	request string
	clock   int64
	version storedb.GetInsightVersionRow
}

type insightEntry struct {
	key  insightKey
	data []byte
}

type insightCache struct {
	mu      sync.Mutex
	order   list.List
	entries map[insightKey]*list.Element
	pending map[insightKey]chan struct{}
	bytes   int
}

func newInsightCache() insightCache {
	return insightCache{
		entries: make(map[insightKey]*list.Element),
		pending: make(map[insightKey]chan struct{}),
	}
}

func (c *insightCache) acquire(ctx context.Context, key insightKey) ([]byte, bool, error) {
	c.mu.Lock()
	if entry := c.entries[key]; entry != nil {
		c.order.MoveToFront(entry)
		c.mu.Unlock()
		return entry.Value.(insightEntry).data, false, nil
	}
	done := c.pending[key]
	if done == nil {
		c.pending[key] = make(chan struct{})
		c.mu.Unlock()
		return nil, true, nil
	}
	c.mu.Unlock()
	select {
	case <-ctx.Done():
		return nil, false, ctx.Err()
	case <-done:
		// Recheck the version before joining another flight. The history
		// may have changed while the earlier request was waiting to read.
		return nil, false, nil
	}
}

func (c *insightCache) finish(start, actual insightKey, message proto.Message) {
	var data []byte
	if message != nil && proto.Size(message) <= maxInsightBytes {
		var err error
		data, err = proto.Marshal(message)
		if err != nil {
			data = nil
		} else if data == nil {
			// A zero-length protobuf is still a valid cached response.
			data = []byte{}
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() {
		close(c.pending[start])
		delete(c.pending, start)
	}()
	if data == nil || c.entries[actual] != nil {
		return
	}
	c.entries[actual] = c.order.PushFront(insightEntry{key: actual, data: data})
	c.bytes += len(data)
	for len(c.entries) > maxCachedInsights || c.bytes > maxInsightBytes {
		last := c.order.Back()
		entry := last.Value.(insightEntry)
		delete(c.entries, entry.key)
		c.bytes -= len(entry.data)
		c.order.Remove(last)
	}
}
