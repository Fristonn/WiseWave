package player

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"wisewave-runtime/internal/innertube"
)

const (
	audioRangeSize     = innertube.AudioRangeBytes
	audioUserAgent     = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36"
	audioReadIdle      = 8 * time.Second
	audioRangeRetries  = 2
	audioRetryDelay    = 250 * time.Millisecond
	audioRetryProgress = 64 << 10
	audioRetryWindow   = 2 * time.Minute
)

type audioHTTPStatus int

func (status audioHTTPStatus) Error() string {
	return fmt.Sprintf("audio request returned HTTP %d", status)
}

func openResolvedAudio(ctx context.Context, client *http.Client, stream *innertube.ResolvedAudioStream, generation uint64) (*http.Response, error) {
	userAgent := stream.UserAgent
	if userAgent == "" {
		userAgent = audioUserAgent
	}
	return openAudioStreamAt(ctx, client, stream.URL, userAgent, generation)
}

func openAudioStream(ctx context.Context, client *http.Client, streamURL, userAgent string) (*http.Response, error) {
	return openAudioStreamAt(ctx, client, streamURL, userAgent, cacheGeneration.Load())
}
func openAudioStreamAt(ctx context.Context, client *http.Client, streamURL, userAgent string, generation uint64) (*http.Response, error) {
	response, err := audioRangeRequest(ctx, client, streamURL, userAgent, 0, true, generation)
	if err != nil || response.StatusCode != http.StatusPartialContent {
		return response, err
	}
	if isUMPResponse(response) {
		_ = response.Body.Close()
		return audioRangeRequest(ctx, client, streamURL, userAgent, 0, false, generation)
	}
	start, end, total, ok := parseAudioContentRange(response.Header.Get("Content-Range"), streamURL)
	if !ok || start != 0 || end >= total || end >= audioRangeSize {
		_ = response.Body.Close()
		return nil, fmt.Errorf("invalid audio range %q", response.Header.Get("Content-Range"))
	}
	rangeCtx, cancel := context.WithCancel(ctx)
	response.Body = &audioRangeReader{
		ctx: rangeCtx, cancel: cancel, client: client, streamURL: streamURL, userAgent: userAgent,
		generation: generation, body: response.Body, total: total, end: end,
	}
	response.ContentLength = total
	response.Header.Del("Content-Range")
	response.StatusCode = http.StatusOK
	response.Status = "200 OK"
	return response, nil
}

func audioRangeRequest(ctx context.Context, client *http.Client, streamURL, userAgent string, start int64, ranged bool, generation uint64) (*http.Response, error) {
	path := ""
	if ranged {
		path = audioRangeCachePath(streamURL, start)
		if cached := readAudioRange(path); cached != nil {
			return cached, nil
		}
	}
	requestCtx, cancel := context.WithCancel(ctx)
	request, err := http.NewRequestWithContext(requestCtx, http.MethodGet, streamURL, nil)
	if err != nil {
		cancel()
		return nil, err
	}
	request.Header.Set("User-Agent", userAgent)
	if ranged {
		request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, start+audioRangeSize-1))
	}
	response, err := client.Do(request)
	if err != nil {
		cancel()
		return nil, err
	}
	response.Body = &audioResponseBody{ReadCloser: response.Body, cancel: cancel}
	if path != "" && response.StatusCode == http.StatusPartialContent && !isUMPResponse(response) {
		actualStart, end, _, ok := parseAudioContentRange(response.Header.Get("Content-Range"), streamURL)
		if ok && actualStart == start && end-start+1 <= audioRangeSize {
			response.Body = &cachingAudioRange{generation: generation, ReadCloser: response.Body, path: path, expected: end - start + 1, saved: savedAudioRange{ContentRange: response.Header.Get("Content-Range"), ContentType: response.Header.Get("Content-Type")}}
		}
	}
	return response, nil
}

type audioResponseBody struct {
	io.ReadCloser
	cancel context.CancelFunc
}

func (body *audioResponseBody) Read(buffer []byte) (int, error) {
	timedOut := make(chan struct{})
	timer := time.AfterFunc(audioReadIdle, func() {
		body.cancel()
		close(timedOut)
	})
	n, err := body.ReadCloser.Read(buffer)
	if !timer.Stop() {
		<-timedOut
		return n, context.DeadlineExceeded
	}
	return n, err
}

func (body *audioResponseBody) Close() error {
	body.cancel()
	return body.ReadCloser.Close()
}

func parseAudioContentRange(value, streamURL string) (int64, int64, int64, bool) {
	parts := strings.Fields(value)
	if len(parts) != 2 || !strings.EqualFold(parts[0], "bytes") {
		return 0, 0, 0, false
	}
	rangeAndTotal := strings.SplitN(parts[1], "/", 2)
	if len(rangeAndTotal) != 2 {
		return 0, 0, 0, false
	}
	bounds := strings.SplitN(rangeAndTotal[0], "-", 2)
	if len(bounds) != 2 {
		return 0, 0, 0, false
	}
	start, startErr := strconv.ParseInt(bounds[0], 10, 64)
	end, endErr := strconv.ParseInt(bounds[1], 10, 64)
	total, totalErr := strconv.ParseInt(rangeAndTotal[1], 10, 64)
	if rangeAndTotal[1] == "*" {
		if parsed, err := url.Parse(streamURL); err == nil {
			total, totalErr = strconv.ParseInt(parsed.Query().Get("clen"), 10, 64)
		}
	}
	return start, end, total, startErr == nil && endErr == nil && totalErr == nil && start >= 0 && end >= start && total > end
}

func isUMPResponse(response *http.Response) bool {
	contentType := strings.ToLower(response.Header.Get("Content-Type"))
	return strings.Contains(contentType, "application/vnd.yt-ump") || strings.Contains(contentType, "application/yt-ump")
}

type audioRangeReader struct {
	generation      uint64
	ctx             context.Context
	cancel          context.CancelFunc
	client          *http.Client
	streamURL       string
	userAgent       string
	mu              sync.Mutex
	body            io.ReadCloser
	total           int64
	offset          int64
	lastRetryOffset int64
	retryTimes      [6]time.Time
	retryIndex      int
	pendingRetry    error
	end             int64
	emptyRead       int
	retries         int
	closed          atomic.Bool
}

func (r *audioRangeReader) Read(buffer []byte) (int, error) {
	if len(buffer) == 0 {
		return 0, nil
	}
	for {
		if r.closed.Load() {
			return 0, io.ErrClosedPipe
		}
		if err := r.ctx.Err(); err != nil {
			return 0, err
		}
		if r.offset >= r.total {
			return 0, io.EOF
		}
		if r.pendingRetry != nil {
			cause := r.pendingRetry
			if err := r.retry(cause); err != nil {
				return 0, err
			}
			r.pendingRetry = nil
		}
		body := r.currentBody()
		if body == nil {
			retryable, err := r.openNext()
			if err != nil {
				if !retryable {
					return 0, err
				}
				if err := r.retry(err); err != nil {
					return 0, err
				}
				continue
			}
			body = r.currentBody()
		}
		remaining := r.end - r.offset + 1
		if remaining <= 0 {
			r.clearBody(body)
			continue
		}
		readBuffer := buffer
		if int64(len(readBuffer)) > remaining {
			readBuffer = readBuffer[:int(remaining)]
		}
		n, err := body.Read(readBuffer)
		r.offset += int64(n)
		if n > 0 {
			r.emptyRead = 0

		}
		if n == 0 && err == nil {
			r.emptyRead++
			if r.emptyRead >= 100 {
				err = io.ErrNoProgress
			}
		}
		if r.offset > r.end || err != nil {
			r.clearBody(body)
			r.emptyRead = 0
		}
		if err != nil && r.offset <= r.end {
			if errors.Is(err, io.EOF) {
				err = io.ErrUnexpectedEOF
			}
			r.pendingRetry = err
		}
		if n > 0 {
			return n, nil
		}
	}
}

func (r *audioRangeReader) retry(cause error) error {
	if err := r.ctx.Err(); err != nil {
		return err
	}
	if r.offset-r.lastRetryOffset >= audioRetryProgress {
		r.retries = 0
	}
	now := time.Now()
	if r.retries >= audioRangeRetries || now.Sub(r.retryTimes[r.retryIndex]) < audioRetryWindow {
		return cause
	}
	r.retryTimes[r.retryIndex] = now
	r.retryIndex = (r.retryIndex + 1) % len(r.retryTimes)
	r.lastRetryOffset = r.offset
	r.retries++
	timer := time.NewTimer(audioRetryDelay * time.Duration(r.retries))
	defer timer.Stop()
	select {
	case <-r.ctx.Done():
		return r.ctx.Err()
	case <-timer.C:
		return nil
	}
}

func (r *audioRangeReader) openNext() (bool, error) {
	start := r.offset
	requestedEnd := min(start+audioRangeSize-1, r.total-1)
	response, err := audioRangeRequest(r.ctx, r.client, r.streamURL, r.userAgent, start, true, r.generation)
	if err != nil {
		var requestError *url.Error
		cause := err
		if errors.As(err, &requestError) {
			cause = requestError.Err
		}
		var networkError net.Error
		retryable := errors.As(cause, &networkError) || errors.Is(cause, io.EOF) || errors.Is(cause, io.ErrUnexpectedEOF)
		return retryable, err
	}
	if response.StatusCode != http.StatusPartialContent {
		_ = response.Body.Close()
		status := response.StatusCode
		retryable := status == http.StatusRequestTimeout || status == http.StatusTooManyRequests || status == http.StatusInternalServerError ||
			status == http.StatusBadGateway || status == http.StatusServiceUnavailable || status == http.StatusGatewayTimeout
		return retryable, audioHTTPStatus(status)
	}
	if isUMPResponse(response) {
		_ = response.Body.Close()
		return false, errors.New("unsupported UMP audio range")
	}
	actualStart, end, total, ok := parseAudioContentRange(response.Header.Get("Content-Range"), r.streamURL)
	if !ok || actualStart != start || end > requestedEnd || total != r.total {
		_ = response.Body.Close()
		return false, fmt.Errorf("invalid audio range %q", response.Header.Get("Content-Range"))
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed.Load() {
		_ = response.Body.Close()
		return false, io.ErrClosedPipe
	}
	r.body = response.Body
	r.end = end
	return false, nil
}

func (r *audioRangeReader) Close() error {
	r.closed.Store(true)
	r.cancel()
	r.mu.Lock()
	body := r.body
	r.mu.Unlock()
	if body != nil {
		return body.Close()
	}
	return nil
}

func (r *audioRangeReader) currentBody() io.ReadCloser {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.body
}

func (r *audioRangeReader) clearBody(body io.ReadCloser) {
	_ = body.Close()
	r.mu.Lock()
	if r.body == body {
		r.body = nil
	}
	r.mu.Unlock()
}
