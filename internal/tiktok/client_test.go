package tiktok

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"tiktok-live-recorder/internal/fault"
)

// Use synthetic handles only with local test servers and fake transports.
const (
	testCreator      = "test_79a1dce17690c8c318"
	testOtherCreator = "test_c5b93311f0b6682d57"
)

func TestIDs(t *testing.T) {
	profile := "https://www.tiktok.com/@" + testCreator
	for _, raw := range []string{testCreator, "@" + strings.ToUpper(testCreator), profile + "/live?lang=en", "https://tiktok.com/@" + testCreator, "tiktok.com/@" + testCreator} {
		if id, err := ParseID(raw); err != nil || id != testCreator {
			t.Fatal(raw, id, err)
		}
	}
	for _, raw := range []string{"", "https://evil.invalid/@" + testCreator, "https://tiktok.com.evil.invalid/@" + testCreator, profile + "/video/123", "https://user@tiktok.com/@" + testCreator, "@bad..name", "@bad.", "@spaces here"} {
		if _, err := ParseID(raw); err == nil {
			t.Fatal("accepted", raw)
		}
	}
}

func TestCookieParsing(t *testing.T) {
	for _, raw := range []string{`Cookie: sessionid=synthetic; tt-target-idc=testdc`, `{"tt-target-idc":"testdc","sessionid":"synthetic"}`} {
		got, err := ParseCookie(raw)
		if err != nil || got != "sessionid=synthetic; tt-target-idc=testdc" {
			t.Fatal(got, err)
		}
	}
	for _, raw := range []string{strings.Repeat("a", 32), "sessionid=" + strings.Repeat("a", 32), `{"sessionid":"` + strings.Repeat("a", 32) + `"}`} {
		got, err := ParseCookie(raw)
		if err != nil || got != "sessionid="+strings.Repeat("a", 32) {
			t.Fatal("sessionid-only authentication was rejected", err)
		}
	}
	for _, raw := range []string{"token-only", "tt-target-idc=testdc", "sessionid=x; tt-target-idc=test\nInjected: yes", strings.Repeat("z", 32), strings.Repeat("a", 31)} {
		if _, err := ParseCookie(raw); err == nil {
			t.Fatal("accepted invalid cookie")
		}
	}
}

func TestRestrictedLivePreservesExplicitAccessDenial(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "api-live") {
			w.Write([]byte(`{"statusCode":0,"data":{"liveRoom":{"status":2},"user":{"roomId":"7000000000000000001"}}}`))
			return
		}
		w.Write([]byte(`{"status_code":4003110}`))
	})
	s, err := c.Check(context.Background(), testCreator)
	if !s.Live || !errors.Is(err, ErrAccess) {
		t.Fatal("explicit access denial was replaced by a generic format error", err)
	}
}

func TestSessionValueAuthorizesRestrictedDiscovery(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie("sessionid")
		if err != nil || cookie.Value != strings.Repeat("a", 32) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		json.NewEncoder(w).Encode(webFixture(t, 2))
	})
	c.Configure(strings.Repeat("a", 32), 0)
	s, err := c.Check(context.Background(), testCreator)
	if err != nil || !s.Live || len(s.Sources) == 0 {
		t.Fatal("sessionid-only request did not authenticate", err)
	}
}

func TestOriginalQualityIsNotDowngradedForPlayerCompatibility(t *testing.T) {
	sources := ordered([]Source{
		{URL: "https://media.example.invalid/hevc.flv", Quality: "origin", Codec: "h265", Width: 1080, Height: 1920},
		{URL: "https://media.example.invalid/avc.flv", Quality: "hd", Codec: "h264", Width: 720, Height: 1280},
	})
	if len(sources) != 2 || sources[0].Quality != "origin" || sources[0].Codec != "h265" || sources[0].Width != 1080 {
		t.Fatal("original quality was downgraded for playback compatibility")
	}
}

func sdkFixture(t *testing.T) string {
	t.Helper()
	data, err := json.Marshal(map[string]any{"data": map[string]any{
		"origin": map[string]any{"main": map[string]string{"flv": "https://media.example.invalid/source.flv?sign=synthetic", "sdk_params": `{"VCodec":"h264","resolution":"1920x1080","vbitrate":4000000}`}},
		"hd":     map[string]any{"main": map[string]string{"flv": "https://media.example.invalid/hd.flv", "sdk_params": `{"VCodec":"h264","resolution":"1280x720","vbitrate":1800000}`}},
		"ao":     map[string]any{"main": map[string]string{"flv": "https://media.example.invalid/audio.flv"}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func webFixture(t *testing.T, status int) map[string]any {
	t.Helper()
	return map[string]any{"statusCode": 0, "data": map[string]any{"user": map[string]any{"roomId": "7000000000000000001", "uniqueId": testCreator, "nickname": "Demo Creator"}, "liveRoom": map[string]any{"status": status, "streamData": map[string]any{"pull_data": map[string]string{"stream_data": sdkFixture(t)}}}}}
}

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	c := NewClient()
	c.base = server.URL
	c.webcast = server.URL
	c.http = server.Client()
	c.Configure("", 0)
	return c
}

func TestSingleRequestDiscoveryAndOriginalQuality(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.URL.Query().Get("uniqueId") != testCreator || r.Header.Get("User-Agent") != UserAgent {
			t.Error("incorrect request identity")
		}
		json.NewEncoder(w).Encode(webFixture(t, 2))
	})
	s, err := c.Check(context.Background(), "@"+testCreator)
	if err != nil || !s.Live || s.RoomID != "7000000000000000001" || len(s.Sources) != 2 || s.Sources[0].Quality != "origin" || s.Sources[0].Width != 1920 || calls.Load() != 1 {
		t.Fatal(s, err, calls.Load())
	}
}

func TestOfflineAndErrorsAreDistinct(t *testing.T) {
	for _, test := range []struct {
		name, body string
		want       error
	}{
		{"not found", `{"statusCode":19881007,"message":"user_not_found"}`, ErrNotFound},
		{"missing schema", `{}`, ErrBlocked},
		{"login", `{"statusCode":4003110}`, ErrAccess},
		{"HTML", `<html>challenge</html>`, ErrBlocked},
	} {
		t.Run(test.name, func(t *testing.T) {
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(test.body)) })
			_, err := c.Check(context.Background(), testCreator)
			if !errors.Is(err, test.want) {
				t.Fatal(err)
			}
		})
	}
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) { json.NewEncoder(w).Encode(webFixture(t, 4)) })
	s, err := c.Check(context.Background(), testCreator)
	if err != nil || s.Live || len(s.Sources) > 0 {
		t.Fatal(s, err)
	}
}

func TestFallbackAndKnownLiveWithoutPlayback(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "api-live") {
			w.Write([]byte(`{"statusCode":0,"data":{"liveRoom":{"status":2},"user":{"roomId":"7000000000000000001"}}}`))
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"status_code": 0, "data": map[string]any{"status": 2, "id_str": "7000000000000000001", "stream_url": map[string]any{"flv_pull_url": map[string]string{"HD1": "https://media.example.invalid/live.flv"}}}})
	})
	s, err := c.Check(context.Background(), testCreator)
	if err != nil || !s.Live || len(s.Sources) != 1 {
		t.Fatal(s, err)
	}
}

func TestRateLimitBackoffIsSharedAndDoesNotBlockTheQueue(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1); w.WriteHeader(http.StatusTooManyRequests) })
	if _, err := c.Check(context.Background(), testCreator); !errors.Is(err, ErrRateLimited) {
		t.Fatal(err)
	}
	if _, err := c.Check(context.Background(), testOtherCreator); !errors.Is(err, ErrRateLimited) {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatal("shared rate limit did not suppress further API requests")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestAccountValidationUsesCookiesAndChecksExpiry(t *testing.T) {
	valid := true
	calls := 0
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if !strings.Contains(r.Header.Get("Cookie"), "sessionid=synthetic") {
			t.Error("cookie missing")
		}
		if valid {
			w.Write([]byte(`{"message":"success","data":{"user_id_str":"7000000000000000002","username":"demo-viewer","screen_name":"Demo Viewer","avatar_url":"https://cdn.example/avatar.png"}}`))
		} else {
			w.Write([]byte(`{"message":"error","data":{"error_code":13}}`))
		}
	})
	c.Configure("sessionid=synthetic; tt-target-idc=testdc", 0)
	a, err := c.Account(context.Background())
	if err != nil || a.Username != "demo-viewer" || a.Name != "Demo Viewer" || a.Avatar != "https://cdn.example/avatar.png" || calls != 1 {
		t.Fatal(a, err)
	}
	valid = false
	if _, err = c.Account(context.Background()); !errors.Is(err, ErrSessionExpired) {
		t.Fatal("accepted expired session")
	}
}

func TestCanceledRateWaitAndRedactedTransportErrors(t *testing.T) {
	c := NewClient()
	c.next = time.Now().Add(time.Hour)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Check(ctx, testCreator); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	c.next = time.Time{}
	c.Configure("sessionid=synthetic", 0)
	c.http = &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		return nil, errors.New("https://secret.invalid/?token=synthetic-secret")
	})}
	_, err := c.Check(context.Background(), testCreator)
	if err == nil || strings.Contains(err.Error(), "synthetic-secret") || strings.Contains(fault.Details(err), "synthetic-secret") {
		t.Fatal(err)
	}
}
