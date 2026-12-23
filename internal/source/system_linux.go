package source

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

func readCounters() (counters, error) {
	c := counters{at: time.Now()}
	b, err := os.ReadFile("/proc/stat")
	if err != nil {
		return c, err
	}
	line, _, _ := strings.Cut(string(b), "\n")
	f := strings.Fields(line)
	if len(f) < 6 || f[0] != "cpu" {
		return c, errors.New("unexpected /proc/stat")
	}
	for i, s := range f[1:min(len(f), 9)] { // guest time is already in user time
		v, _ := strconv.ParseUint(s, 10, 64)
		c.total += v
		if i != 3 && i != 4 { // idle, iowait
			c.busy += v
		}
	}
	if b, err := os.ReadFile("/proc/net/dev"); err == nil {
		for line := range strings.SplitSeq(string(b), "\n") {
			name, rest, ok := strings.Cut(line, ":")
			name = strings.TrimSpace(name)
			if f := strings.Fields(rest); ok && len(f) >= 9 && physical(name) {
				rx, _ := strconv.ParseUint(f[0], 10, 64)
				tx, _ := strconv.ParseUint(f[8], 10, 64)
				c.rx, c.tx = c.rx+rx, c.tx+tx
			}
		}
	}
	return c, nil
}

// physical skips interfaces that would count the same traffic twice.
func physical(name string) bool {
	for _, p := range []string{"lo", "docker", "br-", "veth", "virbr", "tun", "tap", "wg", "vnet", "cni", "flannel", "cali"} {
		if strings.HasPrefix(name, p) {
			return false
		}
	}
	return name != ""
}

func readSystem(s *System) error {
	s.Hostname, _ = os.Hostname()
	s.Cores = runtime.NumCPU()
	b, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return err
	}
	mem := map[string]uint64{}
	for line := range strings.SplitSeq(string(b), "\n") {
		k, v, _ := strings.Cut(line, ":")
		if f := strings.Fields(v); len(f) > 0 {
			n, _ := strconv.ParseUint(f[0], 10, 64)
			mem[k] = n * 1024
		}
	}
	s.MemTotal = mem["MemTotal"]
	s.MemUsed = s.MemTotal - min(mem["MemAvailable"], s.MemTotal)
	if s.MemTotal > 0 {
		s.MemPercent = float64(s.MemUsed) / float64(s.MemTotal) * 100
	}
	s.SwapTotal, s.SwapUsed = mem["SwapTotal"], mem["SwapTotal"]-min(mem["SwapFree"], mem["SwapTotal"])
	s.Load = []float64{}
	if b, err := os.ReadFile("/proc/loadavg"); err == nil {
		for i, f := range strings.Fields(string(b)) {
			if v, err := strconv.ParseFloat(f, 64); err == nil && i < 3 {
				s.Load = append(s.Load, v)
			}
		}
	}
	if b, err := os.ReadFile("/proc/uptime"); err == nil {
		if f := strings.Fields(string(b)); len(f) > 0 {
			s.Uptime, _ = strconv.ParseFloat(f[0], 64)
		}
	}
	s.Temperature = temperature()
	return nil
}

func temperature() *float64 {
	hw, _ := filepath.Glob("/sys/class/hwmon/hwmon*")
	for _, d := range hw {
		name, _ := os.ReadFile(filepath.Join(d, "name"))
		switch strings.TrimSpace(string(name)) {
		case "coretemp", "k10temp", "zenpower", "cpu_thermal":
			if t := readMilli(filepath.Join(d, "temp1_input")); t != nil {
				return t
			}
		}
	}
	return readMilli("/sys/class/thermal/thermal_zone0/temp")
}

func readMilli(file string) *float64 {
	b, err := os.ReadFile(file)
	if err != nil {
		return nil
	}
	v, err := strconv.ParseFloat(strings.TrimSpace(string(b)), 64)
	if err != nil {
		return nil
	}
	return new(v / 1000)
}

func diskUsage(path string) (Disk, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Disk{}, err
	}
	bs := uint64(st.Bsize) //nolint:gosec // block size is positive
	d := Disk{Path: path, Total: st.Blocks * bs, Free: st.Bavail * bs}
	d.Used = (st.Blocks - st.Bfree) * bs
	if usable := d.Used + d.Free; usable > 0 {
		d.Percent = float64(d.Used) / float64(usable) * 100
	}
	return d, nil
}
