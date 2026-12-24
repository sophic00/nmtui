package speedtest

import (
	"context"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/http/httptrace"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	PhasePing     = "ping"
	PhaseDownload = "download"
	PhaseUpload   = "upload"
)

// downloadBytesPerRequest sizes a single GET. Cloudflare rejects large
// values (100MB+ returns 403), so stay at the 25MB size its own speed
// test uses; workers re-request on EOF anyway.
const downloadBytesPerRequest = 25_000_000

// uploadBytesPerRequest sizes a single POST body; workers re-POST on completion.
const uploadBytesPerRequest = 200_000_000

// progressTick is how often Run invokes report during download/upload.
const progressTick = 200 * time.Millisecond

type Config struct {
	DownloadFor time.Duration
	UploadFor   time.Duration
	Streams     int
	BaseURL     string
	// MaxBytes caps total transfer per phase as a safety valve
	// (e.g. gigabit link x 10s). <=0 means no cap.
	MaxBytes int64
	// PingSamples defaults to 5.
	PingSamples int
	// Client allows tests to inject a custom *http.Client. Nil uses http.DefaultClient.
	Client *http.Client
}

func DefaultConfig() Config {
	return Config{
		DownloadFor: 10 * time.Second,
		UploadFor:   10 * time.Second,
		Streams:     4,
		BaseURL:     "https://speed.cloudflare.com",
		MaxBytes:    800_000_000,
		PingSamples: 5,
	}
}

func QuickConfig() Config {
	return Config{
		DownloadFor: 5 * time.Second,
		UploadFor:   5 * time.Second,
		Streams:     2,
		BaseURL:     "https://speed.cloudflare.com",
		MaxBytes:    400_000_000,
		PingSamples: 3,
	}
}

func (c *Config) withDefaults() Config {
	cfg := *c
	if cfg.DownloadFor <= 0 {
		cfg.DownloadFor = 10 * time.Second
	}
	if cfg.UploadFor <= 0 {
		cfg.UploadFor = 10 * time.Second
	}
	if cfg.Streams <= 0 {
		cfg.Streams = 4
	}
	cfg.BaseURL = strings.TrimRight(cfg.BaseURL, "/")
	if cfg.BaseURL == "" {
		cfg.BaseURL = "https://speed.cloudflare.com"
	}
	if cfg.PingSamples <= 0 {
		cfg.PingSamples = 5
	}
	return cfg
}

// Result holds the outcome of a speed test run.
// LatencyMs is the minimum post-warmup RTT; JitterMs is the RTT standard deviation.
type Result struct {
	DownloadMbps float64
	UploadMbps   float64
	LatencyMs    float64
	JitterMs     float64
	Server       string
	// Interface is the network interface the traffic actually used. It follows
	// the system route, so it can be Ethernet or a VPN. Empty when unknown.
	Interface string
	At        time.Time
}

// Progress is one live update. The single PhasePing update is sent when the
// latency measurement is done and only sets LatencyMs and Interface.
type Progress struct {
	Phase       string
	Elapsed     time.Duration
	TotalBytes  int64
	InstantMbps float64
	AvgMbps     float64
	LatencyMs   float64
	Interface   string
}

func FormatMbps(m float64) string {
	if m < 0 {
		m = 0
	}
	switch {
	case m >= 1000:
		return fmt.Sprintf("%.2f Gbps", m/1000)
	case m >= 10:
		return fmt.Sprintf("%.1f Mbps", m)
	default:
		return fmt.Sprintf("%.2f Mbps", m)
	}
}

func Mbps(bytes int64, elapsed time.Duration) float64 {
	if elapsed <= 0 || bytes <= 0 {
		return 0
	}
	return float64(bytes) * 8 / elapsed.Seconds() / 1e6
}

func clientFor(cfg Config) (*http.Client, func()) {
	if cfg.Client != nil {
		return cfg.Client, func() {}
	}
	var tr *http.Transport
	if base, ok := http.DefaultTransport.(*http.Transport); ok {
		tr = base.Clone()
	} else {
		tr = &http.Transport{}
	}
	tr.MaxIdleConnsPerHost = max(cfg.Streams, 4)
	tr.ResponseHeaderTimeout = 15 * time.Second
	return &http.Client{Transport: tr}, tr.CloseIdleConnections
}

// Run performs ping -> download -> upload sequentially, invoking report
// (which may be nil) with live progress. It respects ctx cancellation,
// including aborting mid-phase promptly.
func Run(ctx context.Context, cfg Config, report func(Progress)) (Result, error) {
	cfg = cfg.withDefaults()
	client, cleanup := clientFor(cfg)
	defer cleanup()

	var res Result
	res.Server = cfg.BaseURL
	res.At = time.Now()

	if err := ctx.Err(); err != nil {
		return res, err
	}

	// The first request opens the connection the rest of the test reuses.
	var localAddr net.Addr
	pingCtx := httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(info httptrace.GotConnInfo) { localAddr = info.Conn.LocalAddr() },
	})
	latency, jitter, err := runPing(pingCtx, client, cfg)
	if err != nil {
		return res, err
	}
	res.LatencyMs = latency
	res.JitterMs = jitter
	res.Interface = interfaceFor(localAddr)
	if report != nil {
		report(Progress{Phase: PhasePing, LatencyMs: latency, Interface: res.Interface})
	}

	down, err := runDownload(ctx, client, cfg, report)
	if err != nil {
		return res, err
	}
	res.DownloadMbps = down

	up, err := runUpload(ctx, client, cfg, report)
	if err != nil {
		return res, err
	}
	res.UploadMbps = up

	return res, nil
}

// interfaceFor returns the name of the interface that owns addr, or "".
func interfaceFor(addr net.Addr) string {
	tcp, ok := addr.(*net.TCPAddr)
	if !ok {
		return ""
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return ""
	}
	for _, iface := range ifaces {
		addrs, err := iface.Addrs()
		if err != nil {
			continue
		}
		for _, a := range addrs {
			if n, ok := a.(*net.IPNet); ok && n.IP.Equal(tcp.IP) {
				return iface.Name
			}
		}
	}
	return ""
}

// MaxTransfer is the most data a run with cfg can use, or 0 for unlimited.
func (c Config) MaxTransfer() int64 {
	return 2 * max(c.MaxBytes, 0)
}

func runPing(ctx context.Context, client *http.Client, cfg Config) (latencyMs, jitterMs float64, err error) {
	url := cfg.BaseURL + "/__down?bytes=0"
	samples := make([]float64, 0, cfg.PingSamples)
	// The first request opens the connection (DNS, TCP, TLS); measure it only
	// as a warm-up so the samples reflect network latency, not setup.
	for i := 0; i <= cfg.PingSamples; i++ {
		if err := ctx.Err(); err != nil {
			return 0, 0, err
		}
		start := time.Now()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return 0, 0, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, 0, fmt.Errorf("ping: %w", err)
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64))
		_ = resp.Body.Close()
		if resp.StatusCode >= 400 {
			return 0, 0, fmt.Errorf("ping: server returned %s", resp.Status)
		}
		if i > 0 {
			samples = append(samples, float64(time.Since(start).Microseconds())/1000)
		}
		if i < cfg.PingSamples {
			select {
			case <-ctx.Done():
				return 0, 0, ctx.Err()
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	if len(samples) == 0 {
		return 0, 0, fmt.Errorf("ping: no samples collected")
	}
	min := samples[0]
	var sum float64
	for _, s := range samples {
		if s < min {
			min = s
		}
		sum += s
	}
	mean := sum / float64(len(samples))
	var variance float64
	for _, s := range samples {
		d := s - mean
		variance += d * d
	}
	variance /= float64(len(samples))
	return min, math.Sqrt(variance), nil
}

func runDownload(ctx context.Context, client *http.Client, cfg Config, report func(Progress)) (float64, error) {
	url := fmt.Sprintf("%s/__down?bytes=%d", cfg.BaseURL, downloadBytesPerRequest)
	return runTransfer(ctx, cfg.DownloadFor, PhaseDownload, "received", cfg, report, func(windowCtx context.Context, total *atomic.Int64) (int, error) {
		req, err := http.NewRequestWithContext(windowCtx, http.MethodGet, url, nil)
		if err != nil {
			return 0, err
		}
		resp, err := client.Do(req)
		if err != nil {
			return 0, err
		}
		if resp.StatusCode >= 400 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 256))
			_ = resp.Body.Close()
			return resp.StatusCode, nil
		}
		_, _ = io.Copy(io.Discard, &countingReader{r: resp.Body, total: total, cap: cfg.MaxBytes})
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	})
}

func runUpload(ctx context.Context, client *http.Client, cfg Config, report func(Progress)) (float64, error) {
	url := cfg.BaseURL + "/__up"
	return runTransfer(ctx, cfg.UploadFor, PhaseUpload, "sent", cfg, report, func(windowCtx context.Context, total *atomic.Int64) (int, error) {
		size := int64(uploadBytesPerRequest)
		if cfg.MaxBytes > 0 {
			left := cfg.MaxBytes - total.Load()
			if left <= 0 {
				return 0, nil
			}
			if left < size {
				size = left
			}
		}
		var reqSent atomic.Int64
		body := &countingReader{r: &zeroReader{remaining: size}, total: total, sent: &reqSent, cap: cfg.MaxBytes}
		req, err := http.NewRequestWithContext(windowCtx, http.MethodPost, url, body)
		if err != nil {
			return 0, err
		}
		req.ContentLength = size
		req.Header.Set("Content-Type", "application/octet-stream")
		resp, err := client.Do(req)
		if err != nil {
			if windowCtx.Err() == nil && ctx.Err() == nil {
				total.Add(-reqSent.Load())
			}
			return 0, err
		}
		if resp.StatusCode >= 400 {
			_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 256))
			_ = resp.Body.Close()
			if windowCtx.Err() == nil && ctx.Err() == nil {
				total.Add(-reqSent.Load())
			}
			return resp.StatusCode, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64))
		_ = resp.Body.Close()
		return resp.StatusCode, nil
	})
}

func runTransfer(
	ctx context.Context,
	duration time.Duration,
	phase string,
	emptyVerb string,
	cfg Config,
	report func(Progress),
	step func(windowCtx context.Context, total *atomic.Int64) (int, error),
) (float64, error) {
	// Hard deadline for the measurement window; workers keep re-requesting
	// until windowCtx expires.
	windowCtx, windowCancel := context.WithTimeout(ctx, duration)
	defer windowCancel()

	var total atomic.Int64
	var successes atomic.Int64
	var failures atomic.Int64
	var lastStatus atomic.Int64
	var wg sync.WaitGroup
	for i := 0; i < cfg.Streams; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				if windowCtx.Err() != nil || ctx.Err() != nil {
					return
				}
				if cfg.MaxBytes > 0 && total.Load() >= cfg.MaxBytes {
					return
				}
				status, err := step(windowCtx, &total)
				if windowCtx.Err() != nil || ctx.Err() != nil {
					return
				}
				if cfg.MaxBytes > 0 && total.Load() >= cfg.MaxBytes {
					if err == nil && status > 0 && status < 400 {
						successes.Add(1)
					}
					return
				}
				if err == nil && status < 400 {
					successes.Add(1)
					continue
				}
				failures.Add(1)
				if status >= 400 {
					lastStatus.Store(int64(status))
				}
				// Transient error: brief backoff, then retry within window.
				select {
				case <-windowCtx.Done():
					return
				case <-time.After(200 * time.Millisecond):
				}
			}
		}()
	}

	start := time.Now()
	lastTime := start
	var lastBytes int64
	ticker := time.NewTicker(progressTick)
	defer ticker.Stop()
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
loop:
	for {
		select {
		case <-ticker.C:
			now := time.Now()
			n := total.Load()
			inst := Mbps(n-lastBytes, now.Sub(lastTime))
			lastBytes, lastTime = n, now
			if report != nil {
				report(Progress{
					Phase:       phase,
					Elapsed:     now.Sub(start),
					TotalBytes:  n,
					InstantMbps: inst,
					AvgMbps:     Mbps(n, now.Sub(start)),
				})
			}
		case <-done:
			break loop
		case <-windowCtx.Done():
			// Measurement window over (or parent canceled); wait briefly for
			// in-flight workers to exit without hanging forever on a stuck server.
			wait := 5 * time.Second
			if ctx.Err() != nil {
				wait = 2 * time.Second
			}
			select {
			case <-done:
			case <-time.After(wait):
			}
			break loop
		}
	}
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	elapsed := time.Since(start)
	if elapsed > duration {
		elapsed = duration
	}
	n := total.Load()
	if n < 0 {
		n = 0
	}
	if failures.Load() > 0 && (n == 0 || (successes.Load() == 0 && lastStatus.Load() != 0)) {
		if code := lastStatus.Load(); code != 0 {
			return 0, fmt.Errorf("%s: server returned HTTP %d", phase, code)
		}
		return 0, fmt.Errorf("%s: no data %s (%d failed requests)", phase, emptyVerb, failures.Load())
	}
	if report != nil {
		report(Progress{Phase: phase, Elapsed: elapsed, TotalBytes: n, InstantMbps: Mbps(n, elapsed), AvgMbps: Mbps(n, elapsed)})
	}
	return Mbps(n, elapsed), nil
}

type countingReader struct {
	r     io.Reader
	total *atomic.Int64
	sent  *atomic.Int64
	cap   int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.cap > 0 {
		if left := c.cap - c.total.Load(); left <= 0 {
			return 0, io.EOF
		} else if int64(len(p)) > left {
			p = p[:left]
		}
	}
	n, err := c.r.Read(p)
	if n > 0 {
		c.total.Add(int64(n))
		if c.sent != nil {
			c.sent.Add(int64(n))
		}
	}
	return n, err
}

// zeroReader yields n zero bytes without allocating a giant buffer.
type zeroReader struct {
	remaining int64
}

func (z *zeroReader) Read(p []byte) (int, error) {
	if z.remaining <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > z.remaining {
		p = p[:z.remaining]
	}
	clear(p)
	z.remaining -= int64(len(p))
	return len(p), nil
}
