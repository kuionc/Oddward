// SPDX-License-Identifier: GPL-3.0-or-later

package telemetry

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/nerv-base/Oddward/internal/database"
)

type activeRequest struct {
	cancel context.CancelFunc
	done   chan struct{}
	err    error
}

// Active 仅由调用方在已获授权时触发。同一实例只合并同一 UTC 日发起的请求。
func (c *Client) Active(ctx context.Context) error {
	if !c.Available() || c.dir == "" {
		return errUnavailable
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	c.mu.Lock()
	day := c.now().UTC().Format(time.DateOnly)
	if current := c.active[day]; current != nil {
		c.mu.Unlock()
		select {
		case <-current.done:
			return current.err
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	current := &activeRequest{cancel: cancel, done: make(chan struct{})}
	c.active[day] = current
	c.mu.Unlock()

	current.err = c.withLock(ctx, c.sendActive)
	cancel()
	c.mu.Lock()
	if c.active[day] == current {
		delete(c.active, day)
	}
	close(current.done)
	c.mu.Unlock()
	return current.err
}

// Clear 取消本实例的活跃请求。调用方须先停止调度，重新授权后再调用 Active。
func (c *Client) Clear() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	for day, current := range c.active {
		current.cancel()
		delete(c.active, day)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*timeout)
	defer cancel()
	return c.withLock(ctx, func(_ context.Context, path string) error {
		err := os.Remove(path)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	})
}

// 同目录的启动器共用专用锁，覆盖标识轮换、限时请求及确认写入。
// 等锁期间若已撤销，拿到锁后也不能重新写回标识。
func (c *Client) withLock(ctx context.Context, fn func(context.Context, string) error) error {
	if c.dir == "" {
		return errUnavailable
	}
	if err := os.MkdirAll(c.dir, 0700); err != nil {
		return err
	}
	lock, err := database.AcquireLock(ctx, filepath.Join(c.dir, "telemetry.lock"))
	if err != nil {
		return err
	}
	defer lock.Release()
	if err := ctx.Err(); err != nil {
		return err
	}
	return fn(ctx, filepath.Join(c.dir, "telemetry.json"))
}

type activity struct {
	Month string `json:"month"`
	ID    string `json:"monthly_id"`
	Day   string `json:"accepted_day,omitempty"`
}

func (a activity) save(path string) error {
	data, err := json.Marshal(a)
	if err != nil {
		return err
	}
	return database.WriteMirror(path, data)
}

func (c *Client) sendActive(ctx context.Context, path string) error {
	var a activity
	data, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	now := c.now().UTC()
	month, day := now.Format("2006-01"), now.Format(time.DateOnly)
	if json.Unmarshal(data, &a) != nil || a.Month != month || !identifierPattern.MatchString(a.ID) {
		var id [16]byte
		rand.Read(id[:])
		a = activity{Month: month, ID: hex.EncodeToString(id[:])}
		// 先保存标识，服务已收到但响应丢失时仍能按同一编号去重。
		if err := a.save(path); err != nil {
			return err
		}
	}
	if a.Day == day {
		return nil
	}
	if _, err := c.post(ctx, "/v1/active", map[string]string{"monthly_id": a.ID, "day": day, "version": c.version}); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	a.Day = day
	return a.save(path)
}
