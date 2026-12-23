package source

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/url"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Cameras are read with ffmpeg, which understands every RTSP dialect and codec
// (browsers understand neither RTSP nor, mostly, H.265). A process runs only
// while somebody watches. Viewers poll for the newest picture instead of
// holding a connection each: browsers allow six connections per host, and a
// few permanent streams would block the rest of the board.

const (
	maxCameras    = 200 // known addresses
	maxRunning    = 32
	cameraIdle    = 10 * time.Second // stop after the last viewer
	cameraStall   = 20 * time.Second // restart when no picture arrives
	cameraRetry   = 5 * time.Second  // pause after a failure
	maxFrame      = 8 << 20
	maxCameraFPS  = 15
	maxCameraSize = 1920
)

type cameraSpec struct {
	URL       string  `json:"url"`
	User      string  `json:"user"`
	Password  string  `json:"password"`
	Transport string  `json:"transport"`
	FPS       float64 `json:"fps"`
	Width     float64 `json:"width"`
}

type camera struct {
	spec cameraSpec

	mu      sync.Mutex
	running bool
	seq     int64
	frame   []byte
	seen    time.Time // last request
	last    time.Time // last picture
	failed  time.Time
	err     error
}

type cameraHub struct {
	key    []byte
	ctx    context.Context //nolint:containedctx // lifetime of the processes
	cancel context.CancelFunc
	wg     sync.WaitGroup

	mu    sync.Mutex
	cams  map[string]*camera
	order []string
}

func newCameraHub() *cameraHub {
	key := make([]byte, 32)
	_, _ = rand.Read(key)
	ctx, cancel := context.WithCancel(context.Background())
	return &cameraHub{key: key, ctx: ctx, cancel: cancel, cams: map[string]*camera{}}
}

func (h *cameraHub) close() {
	h.cancel()
	h.wg.Wait()
}

func (s *cameraSpec) address() (string, error) {
	u, err := url.Parse(strings.TrimSpace(s.URL))
	if err != nil || u.Host == "" || !slices.Contains([]string{"rtsp", "rtsps", "http", "https"}, u.Scheme) {
		return "", errors.New("the camera address must start with rtsp://, rtsps://, http:// or https://")
	}
	if s.User != "" {
		u.User = url.UserPassword(s.User, s.Password)
	}
	return u.String(), nil
}

// register makes a stream address the page can use. It reveals nothing about
// the camera and only exists for cameras that some widget has asked for.
func (h *cameraHub) register(args map[string]any) (any, error) {
	raw, err := json.Marshal(args)
	if err != nil {
		return nil, err
	}
	var s cameraSpec
	if err := json.Unmarshal(raw, &s); err != nil {
		return nil, errors.New("camera: args are url, user, password, transport, fps and width")
	}
	if _, err := s.address(); err != nil {
		return nil, err
	}
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, errors.New("ffmpeg is not installed on the HomeDash server")
	}
	s.FPS = min(max(cmp.Or(s.FPS, 5), 0.1), maxCameraFPS)
	s.Width = min(max(cmp.Or(s.Width, 640), 160), maxCameraSize)
	if s.Transport != "udp" {
		s.Transport = "tcp"
	}
	spec, err := json.Marshal(s)
	if err != nil {
		return nil, err
	}
	mac := hmac.New(sha256.New, h.key)
	mac.Write(spec)
	id := hex.EncodeToString(mac.Sum(nil)[:16])
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.cams[id] == nil {
		if len(h.order) >= maxCameras {
			delete(h.cams, h.order[0])
			h.order = h.order[1:]
		}
		h.cams[id] = &camera{spec: s}
		h.order = append(h.order, id)
	}
	return map[string]any{"stream": "/streams/" + id, "fps": s.FPS}, nil
}

// Frame is the newest picture of a stream; JPEG is nil while it starts.
type Frame struct {
	JPEG []byte
	Seq  int64
	FPS  float64
}

// ErrNoStream means the stream id is unknown (for example after a restart).
var ErrNoStream = errors.New("unknown stream")

// CameraFrame returns the newest picture and keeps the camera running.
func (c *Client) CameraFrame(id string) (Frame, error) {
	h := c.cams
	h.mu.Lock()
	cam := h.cams[id]
	active := 0
	for _, o := range h.cams {
		o.mu.Lock()
		if o.running {
			active++
		}
		o.mu.Unlock()
	}
	h.mu.Unlock()
	if cam == nil {
		return Frame{}, ErrNoStream
	}
	cam.mu.Lock()
	defer cam.mu.Unlock()
	cam.seen = time.Now()
	if !cam.running {
		if cam.err != nil && time.Since(cam.failed) < cameraRetry {
			return Frame{}, cam.err
		}
		if active >= maxRunning {
			return Frame{}, fmt.Errorf("more than %d cameras are open", maxRunning)
		}
		if h.ctx.Err() != nil {
			return Frame{}, h.ctx.Err()
		}
		cam.running, cam.err, cam.frame, cam.last = true, nil, nil, time.Now()
		h.wg.Go(func() { cam.run(h.ctx) })
	}
	return Frame{JPEG: cam.frame, Seq: cam.seq, FPS: cam.spec.FPS}, nil
}

func (cam *camera) run(ctx context.Context) {
	err := cam.capture(ctx)
	cam.mu.Lock()
	defer cam.mu.Unlock()
	cam.running, cam.frame = false, nil
	if err != nil && ctx.Err() == nil {
		cam.err, cam.failed = err, time.Now()
		slog.Warn("camera", "host", cam.host(), "error", err)
	}
}

func (cam *camera) host() string {
	u, err := url.Parse(cam.spec.URL)
	if err != nil {
		return ""
	}
	return u.Host
}

func (cam *camera) args(address string) []string {
	a := []string{"-nostdin", "-hide_banner", "-loglevel", "error", "-threads", "1", "-fflags", "nobuffer", "-probesize", "1000000", "-analyzeduration", "1500000", "-protocol_whitelist", "rtsp,rtsps,rtp,srtp,udp,tcp,tls,http,https,crypto"}
	if strings.HasPrefix(address, "rtsp") {
		a = append(a, "-rtsp_transport", cam.spec.Transport, "-timeout", "10000000")
	} else {
		a = append(a, "-rw_timeout", "10000000")
	}
	fps := strconv.FormatFloat(cam.spec.FPS, 'f', -1, 64)
	return append(a, "-i", address, "-an", "-sn", "-dn",
		"-vf", fmt.Sprintf("fps=%s,scale='min(%d,iw)':-2", fps, int(cam.spec.Width)),
		"-c:v", "mjpeg", "-q:v", "6", "-threads", "1", "-f", "image2pipe", "-")
}

// capture reads pictures until nobody watches; that is not an error.
func (cam *camera) capture(parent context.Context) error {
	address, err := cam.spec.address()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancelCause(parent)
	defer cancel(nil)
	idle, stalled := errors.New("idle"), errors.New("no picture from the camera")
	cmd := exec.CommandContext(ctx, "ffmpeg", cam.args(address)...) //nolint:gosec // fixed program, the address is checked
	cmd.WaitDelay = 2 * time.Second
	errOut := &limitWriter{max: 4096}
	cmd.Stderr = errOut
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		tick := time.NewTicker(time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
			}
			cam.mu.Lock()
			seen, last := cam.seen, cam.last
			cam.mu.Unlock()
			if time.Since(seen) > cameraIdle {
				cancel(idle)
			} else if time.Since(last) > cameraStall {
				cancel(stalled)
			}
		}
	}()
	readErr := readJPEGs(stdout, func(b []byte) {
		cam.mu.Lock()
		cam.frame, cam.last = b, time.Now()
		cam.seq++
		cam.mu.Unlock()
	})
	if readErr != nil {
		cancel(readErr)
	}
	waitErr := cmd.Wait()
	switch cause := context.Cause(ctx); {
	case errors.Is(cause, idle):
		return nil
	case cause != nil:
		return cause
	}
	if msg := cam.explain(errOut.String()); msg != "" {
		return errors.New(msg)
	}
	if waitErr != nil {
		return waitErr
	}
	return errors.New("the camera closed the stream")
}

// explain turns ffmpeg's last words into one line without the credentials.
func (cam *camera) explain(s string) string {
	for _, k := range []struct{ has, say string }{
		{"401 Unauthorized", "the camera refused the user name or password"},
		{"404 Not Found", "the camera has no stream at this address"},
		{"Connection refused", "connection refused"},
		{"No route to host", "no route to the camera"},
		{"timed out", "no answer from the camera"},
	} {
		if strings.Contains(s, k.has) {
			return k.say
		}
	}
	lines := strings.Split(strings.TrimSpace(s), "\n")
	line := lines[len(lines)-1]
	if u, err := url.Parse(cam.spec.URL); err == nil && u.Host != "" {
		if i := strings.Index(line, "://"); i >= 0 && strings.Contains(line, u.Host) {
			_, after, _ := strings.Cut(line[i:], u.Host)
			line = u.Host + after
		}
	}
	for _, secret := range []string{cam.spec.Password, url.QueryEscape(cam.spec.Password), url.PathEscape(cam.spec.Password)} {
		if secret != "" {
			line = strings.ReplaceAll(line, secret, "***")
		}
	}
	return strings.TrimSpace(line)
}

// readJPEGs splits a stream of JPEG files. Inside the picture data 0xFF is
// always followed by a zero or a restart marker, so FF D9 is only ever the end.
func readJPEGs(r io.Reader, fn func([]byte)) error {
	br := bufio.NewReaderSize(r, 64<<10)
	var buf bytes.Buffer
	for {
		part, err := br.ReadSlice(0xD9)
		buf.Write(part)
		if buf.Len() > maxFrame {
			return errors.New("the picture is too large")
		}
		if b := buf.Bytes(); err == nil && len(b) >= 4 && b[len(b)-2] == 0xFF {
			fn(bytes.Clone(b))
			buf.Reset()
		}
		if err != nil && !errors.Is(err, bufio.ErrBufferFull) {
			return nil //nolint:nilerr // the end of the process is judged by its exit code
		}
	}
}
