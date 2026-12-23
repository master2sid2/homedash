package source

import (
	"context"
	"sync"
	"time"
)

// Disk is the usage of one mount point.
type Disk struct {
	Path    string  `json:"path"`
	Total   uint64  `json:"total"`
	Used    uint64  `json:"used"`
	Free    uint64  `json:"free"`
	Percent float64 `json:"percent"`
}

// System is the state of the machine homedash runs on.
type System struct {
	Hostname    string    `json:"hostname"`
	CPU         float64   `json:"cpu"` // percent
	Cores       int       `json:"cores"`
	Load        []float64 `json:"load"`
	MemTotal    uint64    `json:"mem_total"`
	MemUsed     uint64    `json:"mem_used"`
	MemPercent  float64   `json:"mem_percent"`
	SwapTotal   uint64    `json:"swap_total"`
	SwapUsed    uint64    `json:"swap_used"`
	Uptime      float64   `json:"uptime"`
	Temperature *float64  `json:"temperature"`
	NetRx       float64   `json:"net_rx"` // bytes per second
	NetTx       float64   `json:"net_tx"`
	Disks       []Disk    `json:"disks"`
	History     History   `json:"history"`
}

// History keeps recent samples for charts.
type History struct {
	CPU []float64 `json:"cpu"`
	Mem []float64 `json:"mem"`
	Rx  []float64 `json:"net_rx"`
	Tx  []float64 `json:"net_tx"`
}

const historyLen = 90

type counters struct {
	at          time.Time
	busy, total uint64
	rx, tx      uint64
}

type systemSampler struct {
	mu   sync.Mutex
	last counters
	hist History
}

func push(h []float64, v float64) []float64 {
	h = append(h, v)
	if len(h) > historyLen {
		h = append([]float64(nil), h[len(h)-historyLen:]...)
	}
	return h
}

func (s *systemSampler) sample(ctx context.Context, args map[string]any) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.last.at.IsZero() {
		c, err := readCounters()
		if err != nil {
			return nil, err
		}
		s.last = c
		select { // rates need two points
		case <-time.After(250 * time.Millisecond):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	cur, err := readCounters()
	if err != nil {
		return nil, err
	}
	var out System
	if err := readSystem(&out); err != nil {
		return nil, err
	}
	if d := cur.total - s.last.total; cur.total > s.last.total && cur.busy >= s.last.busy {
		out.CPU = float64(cur.busy-s.last.busy) / float64(d) * 100
	}
	if sec := cur.at.Sub(s.last.at).Seconds(); sec > 0 && cur.rx >= s.last.rx && cur.tx >= s.last.tx {
		out.NetRx, out.NetTx = float64(cur.rx-s.last.rx)/sec, float64(cur.tx-s.last.tx)/sec
	}
	s.last = cur
	s.hist.CPU, s.hist.Mem = push(s.hist.CPU, out.CPU), push(s.hist.Mem, out.MemPercent)
	s.hist.Rx, s.hist.Tx = push(s.hist.Rx, out.NetRx), push(s.hist.Tx, out.NetTx)
	out.History = s.hist
	paths := []string{}
	if list, ok := args["disks"].([]any); ok {
		for _, v := range list {
			if p, ok := v.(string); ok && p != "" {
				paths = append(paths, p)
			}
		}
	}
	if len(paths) == 0 {
		paths = []string{"/"}
	}
	out.Disks = []Disk{}
	for _, p := range paths {
		if d, err := diskUsage(p); err == nil {
			out.Disks = append(out.Disks, d)
		}
	}
	return normalize(out)
}
