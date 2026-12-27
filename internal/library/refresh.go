package library

import (
	"context"
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/imbytecat/mio/internal/download"
	"github.com/imbytecat/mio/internal/geo"
	"github.com/imbytecat/mio/internal/logs"
)

const (
	// geoAge is how long a copy of a Geo database stays current.
	geoAge = 24 * time.Hour
	// refreshEvery is how often Mio looks for outdated copies.
	refreshEvery = 10 * time.Minute
	// unusedFor is how long a download that is not in the library is kept
	// after its last attempt: someone may be about to save an entry with it.
	unusedFor = 24 * time.Hour
)

// kept is something the library has from elsewhere, current for age.
type kept struct {
	req download.Request
	age time.Duration
}

// downloads are those of the entries, and the Geo databases someone has needed
// so far.
func (l *Library) downloads() ([]kept, error) {
	sources, err := l.Sources.List()
	if err != nil {
		return nil, err
	}
	sets, err := l.RuleSets.List()
	if err != nil {
		return nil, err
	}
	from, err := l.store.GeoAddresses()
	if err != nil {
		return nil, err
	}
	var out []kept
	for _, src := range sources {
		if req, remote := l.Sources.own(src); remote {
			out = append(out, kept{req, src.Spec.MaxAge()})
		}
	}
	for _, set := range sets {
		if req, remote := l.RuleSets.own(set); remote {
			out = append(out, kept{req, set.Spec.MaxAge()})
		}
	}
	for _, name := range geo.Names {
		req := geoRequest(name, from)
		if sn := l.fetcher.State(req); sn != nil && sn.Fetched > 0 {
			out = append(out, kept{req, geoAge})
		}
	}
	return out, nil
}

// Restored has the library get what its entries ask for, once a backup has
// taken the place of all of them.
func (l *Library) Restored() {
	list, err := l.downloads()
	if err != nil {
		slog.Error("恢复备份后无法读取节点库和规则库", "error", err)
		return
	}
	for _, d := range list {
		seen := d.req
		seen.For = ""
		l.fetcher.Obtain(d.req, seen, d.age)
	}
}

// Info is the traffic and expiry a subscription reports; "" without any.
func (l *Library) Info(src *Source) string {
	if req, remote := l.Sources.own(src); remote {
		if sn := l.fetcher.State(req); sn != nil {
			return sn.Info
		}
	}
	return ""
}

// KeepCurrent downloads what the library has from elsewhere again once it is
// older than its interval, so that devices get current content without
// waiting for anyone, and forgets the downloads that are not in the library.
// It returns when ctx ends.
func (l *Library) KeepCurrent(ctx context.Context) {
	t := time.NewTicker(refreshEvery)
	defer t.Stop()
	for {
		if l.Refresh(ctx); ctx.Err() == nil {
			l.prune()
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// Refresh downloads what is outdated.
func (l *Library) Refresh(ctx context.Context) {
	list, err := l.downloads()
	if err != nil {
		slog.Error("后台更新：无法读取节点库和规则库", "error", err)
		return
	}
	var due []download.Request
	for _, d := range list {
		// The next look is a while away. What comes of age before half of it
		// is over is due now, or hourly would be every 70 minutes.
		if l.fetcher.Outdated(d.req, d.age-refreshEvery/2) {
			due = append(due, d.req)
		}
	}
	if len(due) == 0 {
		slog.Debug("后台更新：缓存都在有效期内")
		return
	}
	start := time.Now()
	var failed atomic.Int32
	var wg sync.WaitGroup
	for _, req := range due {
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
			defer cancel()
			if _, err := l.fetcher.Fetch(ctx, req); err != nil {
				failed.Add(1)
			}
		})
	}
	wg.Wait()
	if ctx.Err() != nil {
		return
	}
	// Each download logs its own result.
	slog.Info("后台更新完成", "total", len(due), "failed", failed.Load(), "duration", logs.Since(start))
}

// prune deletes the downloads that are not in the library once nobody has
// tried them for unusedFor.
func (l *Library) prune() {
	list, err := l.downloads()
	if err != nil {
		slog.Error("清理缓存：无法读取节点库和规则库", "error", err)
		return
	}
	keep := make([]string, len(list))
	for i, d := range list {
		keep[i] = d.req.Key()
	}
	if n, err := l.store.PruneSnapshots(keep, time.Now().Add(-unusedFor).Unix()); err != nil {
		slog.Error("无法清理未引用的缓存", "error", err)
	} else if n > 0 {
		slog.Info("已清理未引用的缓存", "count", n)
	}
}
