// Package source fetches the data widgets show: HTTP APIs, feeds, reachability
// checks, the host system, Docker and source plugins.
package source

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/master2sid2/homedash/internal/module"
)

// Request is a fully evaluated request.
type Request struct {
	Source   string
	URL      string
	Method   string
	Headers  map[string]string
	Query    map[string]string
	Form     map[string]string
	JSON     any
	Body     string
	Format   string
	Full     bool
	Insecure bool
	Timeout  time.Duration
	Plugin   string
	Args     map[string]any
}

// Key identifies equal requests in the cache.
func (r Request) Key() string {
	b, err := json.Marshal(r)
	if err != nil {
		return ""
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

type entry struct {
	done    chan struct{}
	value   any
	err     error
	expires time.Time
}

// Client runs requests. Equal requests in flight are merged and results are
// cached, so ten open tabs cost the upstream API as much as one.
type Client struct {
	reg    *module.Registry
	system *systemSampler
	snmp   snmpHistory
	cams   *cameraHub

	mu    sync.Mutex
	cache map[string]*entry
}

// New creates a client.
func New(reg *module.Registry) *Client {
	return &Client{reg: reg, system: &systemSampler{}, cams: newCameraHub(), cache: map[string]*entry{}}
}

// Close stops background work such as camera streams.
func (c *Client) Close() { c.cams.close() }

const (
	defaultTimeout = 10 * time.Second
	maxTimeout     = 2 * time.Minute
	maxCached      = 1000
)

// Fetch runs a request or returns a cached result younger than ttl.
func (c *Client) Fetch(ctx context.Context, r Request, ttl time.Duration) (any, error) {
	key := r.Key()
	if key == "" {
		return nil, errors.New("the request cannot be encoded")
	}
	now := time.Now()
	c.mu.Lock()
	e := c.cache[key]
	if e != nil {
		select {
		case <-e.done:
			if now.After(e.expires) {
				e = nil
			}
		default: // in flight
		}
	}
	if e == nil {
		if len(c.cache) >= maxCached {
			for k, old := range c.cache {
				select {
				case <-old.done:
					if now.After(old.expires) || len(c.cache) >= maxCached {
						delete(c.cache, k)
					}
				default:
				}
			}
		}
		e = &entry{done: make(chan struct{})}
		c.cache[key] = e
		// The work is shared between callers, so it must outlive any one of them.
		go func(e *entry) {
			timeout := r.Timeout
			if timeout <= 0 {
				timeout = defaultTimeout
			}
			ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), min(timeout, maxTimeout))
			defer cancel()
			defer close(e.done)
			defer func() {
				if p := recover(); p != nil {
					e.err = fmt.Errorf("internal error: %v", p)
				}
			}()
			e.value, e.err = c.run(ctx, r)
			keep := ttl
			if e.err != nil {
				keep = min(ttl, 5*time.Second)
			}
			e.expires = time.Now().Add(keep)
		}(e)
	}
	c.mu.Unlock()
	select {
	case <-e.done:
		return e.value, e.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// Forget drops a cached result (used for logins that stopped working).
func (c *Client) Forget(r Request) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.cache, r.Key())
}

func (c *Client) run(ctx context.Context, r Request) (any, error) {
	switch r.Source {
	case "", "http":
		return fetchHTTP(ctx, r)
	case "check":
		return check(ctx, r.Args)
	case "system":
		return c.system.sample(ctx, r.Args)
	case "docker":
		return dockerInfo(ctx, r.Args)
	case "snmp":
		return c.snmp.query(ctx, r.Key(), r.Args)
	case "jsonrpc":
		return jsonRPC(ctx, r.Args)
	case "camera":
		return c.cams.register(r.Args)
	case "plugin":
		return c.runPlugin(ctx, r)
	}
	return nil, fmt.Errorf("unknown source %q (http, check, system, docker, snmp, jsonrpc, camera or plugin)", r.Source)
}

// normalize converts Go structs to the plain JSON shape expressions work with.
func normalize(v any) (any, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	var out any
	err = json.Unmarshal(b, &out)
	return out, err
}
