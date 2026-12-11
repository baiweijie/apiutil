package main

import (
	"bufio"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
)

// streamEvent is one event of a server-sent event stream.
type streamEvent struct {
	Index int
	At    time.Duration
	Event string
	ID    string
	Data  string
}

// streamClient has no overall timeout: a stream stays open until the user
// stops it. Dialling and waiting for the response headers still have one.
var streamClient = &http.Client{Transport: &http.Transport{
	DialContext:           (&net.Dialer{Timeout: requestTimeout}).DialContext,
	ResponseHeaderTimeout: requestTimeout,
}}

// isStream reports whether a response is a server-sent event stream.
func isStream(h http.Header) bool {
	return strings.Contains(strings.ToLower(h.Get("Content-Type")), "text/event-stream")
}

// headerPairs are a response's headers, sorted by name.
func headerPairs(h http.Header) [][2]string {
	var pairs [][2]string
	for k, vs := range h {
		for _, v := range vs {
			pairs = append(pairs, [2]string{k, v})
		}
	}
	sort.Slice(pairs, func(i, j int) bool {
		if pairs[i][0] != pairs[j][0] {
			return pairs[i][0] < pairs[j][0]
		}
		return pairs[i][1] < pairs[j][1]
	})
	return pairs
}

// readEvents reads a server-sent event stream, calling emit with the raw
// text and the events of every chunk it has read. It stops at maxBody.
func readEvents(body io.Reader, start time.Time, emit func(raw string, events []streamEvent, size int)) (size int, truncated bool, err error) {
	reader := bufio.NewReader(body)
	var (
		raw   strings.Builder
		data  []string
		name  string
		id    string
		count int
	)
	flush := func() {
		if raw.Len() == 0 && len(data) == 0 {
			return
		}
		var events []streamEvent
		if len(data) > 0 {
			count++
			events = []streamEvent{{
				Index: count, At: time.Since(start), Event: name, ID: id,
				Data: strings.Join(data, "\n"),
			}}
		}
		emit(raw.String(), events, size)
		raw.Reset()
	}
	for {
		line, readErr := reader.ReadString('\n')
		if line != "" {
			size += len(line)
			raw.WriteString(line)
			trimmed := strings.TrimRight(line, "\r\n")
			switch {
			case trimmed == "":
				flush()
				data, name, id = nil, "", ""
			case strings.HasPrefix(trimmed, ":"):
				// A comment, such as a heartbeat: raw text only.
			default:
				field, value := trimmed, ""
				if i := strings.Index(trimmed, ":"); i >= 0 {
					field, value = trimmed[:i], strings.TrimPrefix(trimmed[i+1:], " ")
				}
				switch field {
				case "data":
					data = append(data, value)
				case "event":
					name = value
				case "id":
					id = value
				}
			}
			if size > maxBody {
				flush()
				return size, true, nil
			}
		}
		if readErr != nil {
			flush()
			if readErr == io.EOF {
				return size, false, nil
			}
			return size, false, readErr
		}
	}
}

// streamChunk is what a stream has read since the chunk before it.
type streamChunk struct {
	start     bool
	head      *response // status, headers and request, with the first chunk
	raw       string
	events    []streamEvent
	size      int
	elapsed   time.Duration
	truncated bool
	stopped   bool
	err       error
	done      bool
}

// applyStream adds a chunk to a response, starting a new one when the stream
// has just begun.
func applyStream(r *response, c streamChunk) *response {
	if c.start || r == nil || !r.Stream {
		r = c.head
	}
	r.Body += c.raw
	r.Events = append(r.Events, c.events...)
	r.Size, r.Elapsed, r.Truncated, r.Stopped = c.size, c.elapsed, c.truncated, c.stopped
	if c.err != nil {
		r.Err = c.err.Error()
	}
	return r
}

// publishStream hands a chunk of a stream to the view thread, to the item
// that sent it and to the editor when it still shows it.
func (a *app) publishStream(win *mygo.Window, at *item, c streamChunk) {
	win.Update(func() {
		if c.done {
			a.sending = false
			a.stopSend = nil
		}
		if at != nil && at.Req != nil {
			at.Req.resp = applyStream(at.Req.resp, c)
			at.Req.err = ""
			if at == a.sel {
				a.resp, a.err = at.Req.resp, ""
				if c.start {
					a.respTab = 0
					a.proto = at.Req.resp.Proto
				}
			}
			return
		}
		a.resp = applyStream(a.resp, c)
		a.err = ""
	})
}

// streamResponse reads a server-sent event stream, publishing what it reads
// as it arrives.
func (a *app) streamResponse(win *mygo.Window, at *item, resp *http.Response, sent *sentRequest, start time.Time, stopped *atomic.Bool) {
	a.publishStream(win, at, streamChunk{
		start: true,
		head: &response{
			Code: resp.StatusCode, Status: resp.Status, Proto: resp.Proto,
			Headers: headerPairs(resp.Header), Request: sent, Stream: true,
		},
		elapsed: time.Since(start),
	})
	size, truncated, err := readEvents(resp.Body, start, func(raw string, events []streamEvent, size int) {
		a.publishStream(win, at, streamChunk{raw: raw, events: events, size: size, elapsed: time.Since(start)})
	})
	c := streamChunk{
		size: size, elapsed: time.Since(start), truncated: truncated,
		stopped: stopped.Load(), done: true,
	}
	if err != nil && !c.stopped {
		c.err = err
	}
	a.publishStream(win, at, c)
}
