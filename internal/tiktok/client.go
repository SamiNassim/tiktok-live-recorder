package tiktok

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"tiktok-live-recorder/internal/fault"
	"tiktok-live-recorder/internal/network"
)

var (
	ErrNotFound       = errors.New("TikTok account or live room not found. Check the username. The account may have changed names or never gone live")
	ErrAccess         = errors.New("TikTok requires a valid account or permission to watch this live")
	ErrUnavailable    = errors.New("streamer is live, but TikTok withheld playback URLs; check the saved session, account permissions, or regional restrictions")
	ErrBlocked        = errors.New("TikTok returned an unexpected response; this check could not be completed")
	ErrRateLimited    = errors.New("TikTok is limiting requests from this connection")
	ErrSessionExpired = errors.New("TikTok session is expired or could not be verified; sign in again and copy a fresh sessionid value")

	errHTTPForbidden = fmt.Errorf("%w (HTTP 403)", ErrAccess)
)

type Source struct {
	URL, Quality, Codec    string
	Width, Height, Bitrate int
}

type Stream struct {
	Live                 bool
	RoomID, Name, Avatar string
	Sources              []Source
}

type Account struct{ ID, Name, Username, Avatar string }

// Client owns one paced API session. Media requests use a separate transport
// and never send account cookies to a CDN.
type Client struct {
	http              *http.Client
	base, webcast     string
	mu                sync.Mutex
	cookie            string
	delay             time.Duration
	next              time.Time
	blockedUntil      time.Time
	webcastFirst      bool
	webcastForMissing map[string]bool
}

func NewClient() *Client {
	return &Client{http: &http.Client{Timeout: 15 * time.Second, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 || req.URL.Scheme != "https" || req.URL.Hostname() != "www.tiktok.com" && req.URL.Hostname() != "webcast.tiktok.com" {
			return errors.New("unexpected TikTok API redirect")
		}
		return nil
	}}, base: Origin, webcast: "https://webcast.tiktok.com", delay: 2 * time.Second}
}

// ConfigureProxy replaces only future API requests, preserving the global pacing queue.
func (c *Client) ConfigureProxy(cfg network.Config) error {
	transport, err := network.NewTransport(cfg)
	if err != nil {
		return err
	}
	c.mu.Lock()
	old := c.http
	client := *old
	client.Transport = network.Protect(transport, cfg)
	c.http = &client
	c.webcastFirst = false
	clear(c.webcastForMissing)
	c.mu.Unlock()
	old.CloseIdleConnections()
	return nil
}

func (c *Client) CloseIdleConnections() {
	c.mu.Lock()
	client := c.http
	c.mu.Unlock()
	client.CloseIdleConnections()
}

func (c *Client) Configure(cookie string, delay time.Duration) {
	if parsed, err := ParseCookie(cookie); err == nil {
		cookie = parsed
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if cookie != c.cookie {
		c.webcastFirst = false
		clear(c.webcastForMissing)
	}
	c.cookie, c.delay = cookie, delay
}

// Forget removes the discovery preference for a removed streamer.
func (c *Client) Forget(id string) {
	c.mu.Lock()
	delete(c.webcastForMissing, id)
	c.mu.Unlock()
}

func (c *Client) get(ctx context.Context, address string, target any) error {
	c.mu.Lock()
	if time.Now().Before(c.blockedUntil) {
		c.mu.Unlock()
		return ErrRateLimited
	}
	at := maxTime(time.Now(), c.next)
	c.next = at.Add(c.delay)
	cookie, client := c.cookie, c.http
	c.mu.Unlock()
	t := time.NewTimer(time.Until(at))
	defer t.Stop()
	select {
	case <-ctx.Done():
		message := "waiting for a turn in the TikTok request queue was interrupted"
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			message = "the TikTok request queue wait timed out before a request could be sent"
		}
		return fault.Wrap(message, ctx.Err())
	case <-t.C:
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return fault.Wrap("could not prepare the TikTok request", errors.Join(ErrBlocked, err))
	}
	req.Header.Set("User-Agent", UserAgent)
	req.Header.Set("Accept", "application/json, text/plain, */*")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9")
	req.Header.Set("Referer", Origin+"/")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	resp, err := client.Do(req)
	if err != nil {
		return fault.Wrap("TikTok did not answer the request: "+fault.Reason(err), err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return fault.Wrap(ErrAccess.Error(), fmt.Errorf("%w (HTTP 401)", ErrAccess))
	case http.StatusForbidden:
		return fault.Wrap(ErrAccess.Error(), errHTTPForbidden)
	case http.StatusTooManyRequests:
		c.mu.Lock()
		c.blockedUntil = time.Now().Add(5 * time.Minute)
		c.mu.Unlock()
		return ErrRateLimited
	case http.StatusOK:
	default:
		if resp.StatusCode >= 500 {
			return fmt.Errorf("TikTok's service is temporarily unavailable (HTTP %d %s)", resp.StatusCode, http.StatusText(resp.StatusCode))
		}
		return fmt.Errorf("TikTok refused the request (HTTP %d %s)", resp.StatusCode, http.StatusText(resp.StatusCode))
	}
	const limit = 4 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return fault.Wrap("TikTok's response could not be read completely", errors.Join(ErrBlocked, err))
	}
	if len(body) > limit {
		return fault.Wrap("TikTok's response exceeded the supported size", ErrBlocked)
	}
	if err := json.Unmarshal(body, target); err != nil {
		return fault.Wrap("TikTok returned an unreadable response; this check could not be completed", errors.Join(ErrBlocked, err))
	}
	return nil
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func (c *Client) checkWeb(ctx context.Context, id string) (Stream, error) {
	params := url.Values{"aid": {"1988"}, "sourceType": {"54"}, "uniqueId": {id}}
	var web webResponse
	if err := c.get(ctx, c.base+"/api-live/user/room/?"+params.Encode(), &web); err != nil {
		return Stream{}, err
	}
	return web.stream()
}

func (c *Client) checkWebcast(ctx context.Context, id string) (Stream, error) {
	params := url.Values{"aid": {"1988"}, "unique_id": {id}}
	var info roomResponse
	if err := c.get(ctx, c.webcast+"/webcast/room/info_by_user/?"+params.Encode(), &info); err != nil {
		return Stream{}, err
	}
	return info.stream()
}

func (c *Client) Check(ctx context.Context, username string) (Stream, error) {
	id, err := ParseID(username)
	if err != nil {
		return Stream{}, err
	}
	c.mu.Lock()
	missing := c.webcastForMissing[id]
	webcastFirst, client, cookie := c.webcastFirst || missing, c.http, c.cookie
	c.mu.Unlock()
	first, fallback := c.checkWeb, c.checkWebcast
	if webcastFirst {
		first, fallback = fallback, first
	}
	primary, err := first(ctx, id)
	if missing && err == nil {
		c.mu.Lock()
		if c.http == client && c.cookie == cookie {
			delete(c.webcastForMissing, id)
		}
		c.mu.Unlock()
	}
	if err == nil || errors.Is(err, ErrNotFound) || errors.Is(err, ErrRateLimited) || ctx.Err() != nil {
		return primary, err
	}
	secondary, secondErr := fallback(ctx, id)
	if secondErr == nil || errors.Is(secondErr, ErrNotFound) {
		// A route-wide 403 can coexist with a valid offline result. A known
		// live room or explicit account denial takes precedence over it.
		forbidden := errors.Is(err, errHTTPForbidden)
		denied := errors.Is(err, ErrAccess) && !forbidden
		if !secondary.Live && (primary.Live || denied) {
			return primary, err
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.http != client || c.cookie != cookie {
			return secondary, secondErr
		}
		// A missing room after a web 403 is useful only for this username.
		// Only a confirmed live or offline result can switch the whole queue.
		if secondErr != nil && forbidden && !webcastFirst {
			if c.webcastForMissing == nil {
				c.webcastForMissing = make(map[string]bool)
			}
			c.webcastForMissing[id] = true
		} else if secondErr == nil && (forbidden || webcastFirst) {
			delete(c.webcastForMissing, id)
			c.webcastFirst = !webcastFirst
		}
		return secondary, secondErr
	}
	if secondary.Live {
		primary = secondary
	}
	if errors.Is(secondErr, ErrRateLimited) {
		return primary, secondErr
	}
	if errors.Is(err, ErrAccess) || errors.Is(secondErr, ErrAccess) {
		return primary, fault.Wrap(ErrAccess.Error(), errors.Join(err, secondErr))
	}
	if primary.Live {
		return primary, fault.Wrap(ErrUnavailable.Error(), errors.Join(ErrUnavailable, err, secondErr))
	}
	return primary, err
}

// Account checks the server-side session, not merely the presence of a cookie.
func (c *Client) Account(ctx context.Context) (Account, error) {
	c.mu.Lock()
	cookie := c.cookie
	c.mu.Unlock()
	if cookie == "" {
		return Account{}, ErrAccess
	}
	var response struct {
		Message string `json:"message"`
		Data    struct {
			ID        string `json:"user_id_str"`
			Username  string `json:"username"`
			Name      string `json:"screen_name"`
			Avatar    string `json:"avatar_url"`
			ErrorCode int    `json:"error_code"`
		} `json:"data"`
	}
	if err := c.get(ctx, c.base+"/passport/web/account/info/?aid=1988&app_language=en&app_name=tiktok_web", &response); err != nil {
		return Account{}, err
	}
	if response.Message != "success" || response.Data.ErrorCode != 0 || response.Data.ID == "" || response.Data.Username == "" {
		return Account{}, ErrSessionExpired
	}
	name := response.Data.Name
	if name == "" {
		name = response.Data.Username
	}
	return Account{response.Data.ID, name, response.Data.Username, response.Data.Avatar}, nil
}
