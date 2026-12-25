package tiktok

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

func TestInactiveRoomIsNotAnAccessFailureAndNeedsNoFallback(t *testing.T) {
	calls := 0
	status := 3
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		if !strings.Contains(r.URL.Path, "api-live") {
			t.Error("a recognized room state triggered a fallback request")
		}
		json.NewEncoder(w).Encode(webFixture(t, status))
	})
	for _, next := range []int{2, 3, 3, 2, 4} {
		status = next
		s, err := c.Check(context.Background(), testCreator)
		if err != nil || s.Live != (next == 2) || (next != 2 && len(s.Sources) != 0) {
			t.Fatal("room transition was misclassified", next, s.Live, err)
		}
	}
	if calls != 5 {
		t.Fatal("unexpected extra discovery requests", calls)
	}
}

func TestFallbackRecognizesInactiveAndFinishedRooms(t *testing.T) {
	for _, body := range []string{
		`{"status_code":0,"data":{"status":3}}`,
		`{"status_code":30003,"data":{"message":"room has finished","prompts":[]}}`,
	} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "api-live") {
				w.Write([]byte(`{}`))
				return
			}
			w.Write([]byte(body))
		})
		s, err := c.Check(context.Background(), testCreator)
		if err != nil || s.Live || len(s.Sources) != 0 {
			t.Fatal("finished room became an API failure", s.Live, err)
		}
	}
}

func TestRoomFallbackAfterWebForbidden(t *testing.T) {
	for _, tt := range []struct {
		name, body string
		live       bool
		wantErr    error
	}{
		{"finished", `{"status_code":30003}`, false, nil},
		{"inactive", `{"status_code":0,"data":{"status":3}}`, false, nil},
		{"ended", `{"status_code":0,"data":{"status":4}}`, false, nil},
		{"live", `{"status_code":0,"data":{"status":2,"stream_url":{"flv_pull_url":{"HD1":"https://media.example.invalid/live.flv"}}}}`, true, nil},
		{"empty room", `{"status_code":0,"data":{ }}`, false, ErrNotFound},
		{"missing account", `{"status_code":10202}`, false, ErrNotFound},
		{"denied", `{"status_code":4003110}`, false, ErrAccess},
		{"inconclusive", `{}`, false, ErrBlocked},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var webCalls atomic.Int32
			c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
				if strings.Contains(r.URL.Path, "api-live") {
					webCalls.Add(1)
					w.WriteHeader(http.StatusForbidden)
					return
				}
				w.Write([]byte(tt.body))
			})
			s, err := c.Check(t.Context(), testCreator)
			if !errors.Is(err, tt.wantErr) || (tt.wantErr == ErrNotFound && errors.Is(err, ErrAccess)) || s.Live != tt.live || (len(s.Sources) > 0) != tt.live {
				t.Fatalf("live=%t, sources=%d, err=%v", s.Live, len(s.Sources), err)
			}
			// Only a conclusive fallback should suppress the next web request.
			wantWebCalls := int32(1)
			if tt.wantErr != nil {
				wantWebCalls++
			}
			_, err = c.Check(t.Context(), testOtherCreator)
			if !errors.Is(err, tt.wantErr) || webCalls.Load() != wantWebCalls {
				t.Fatalf("web requests=%d, err=%v", webCalls.Load(), err)
			}
		})
	}
}

func TestWebcastMissingRoomRequiresAnExplicitEmptyObject(t *testing.T) {
	for _, tt := range []struct {
		body string
		want error
	}{
		{`{"status_code":0,"data":{}}`, ErrNotFound},
		{`{"status_code":0}`, ErrBlocked},
		{`{"status_code":0,"data":null}`, ErrBlocked},
		{`{"status_code":0,"data":{"unexpected":true}}`, ErrBlocked},
		{`{"status_code":0,"data":{"prompts":"login"}}`, ErrAccess},
		{`{"status_code":4003110,"data":{}}`, ErrAccess},
	} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "api-live") {
				if tt.want == ErrNotFound {
					t.Error("missing room triggered an extra request")
				}
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.Write([]byte(tt.body))
		})
		c.webcastFirst = true
		_, err := c.Check(t.Context(), testOtherCreator)
		if !errors.Is(err, tt.want) || (tt.want == ErrNotFound && errors.Is(err, ErrAccess)) {
			t.Fatalf("want %v, got %v", tt.want, err)
		}
	}
}

func TestMissingRoomPrefersWebcastOnlyForThatUsernameUntilRecovery(t *testing.T) {
	var web, webcast atomic.Int32
	var recovered atomic.Bool
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "api-live") {
			web.Add(1)
			if r.URL.Query().Get("uniqueId") == testCreator && !recovered.Load() {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			json.NewEncoder(w).Encode(webFixture(t, 4))
			return
		}
		webcast.Add(1)
		if recovered.Load() {
			w.Write([]byte(`{"status_code":30003}`))
			return
		}
		w.Write([]byte(`{"status_code":0,"data":{}}`))
	})
	check := func(id string, wantErr error, wantWeb, wantWebcast int32) {
		t.Helper()
		_, err := c.Check(t.Context(), id)
		wc, cc := web.Swap(0), webcast.Swap(0)
		if !errors.Is(err, wantErr) || wc != wantWeb || cc != wantWebcast {
			t.Fatalf("web=%d webcast=%d err=%v", wc, cc, err)
		}
	}
	check(testCreator, ErrNotFound, 1, 1)
	check(testOtherCreator, nil, 1, 0)
	check("@"+strings.ToUpper(testCreator), ErrNotFound, 0, 1)
	check(testCreator, ErrNotFound, 0, 1)
	recovered.Store(true)
	check(testCreator, nil, 0, 1)
	check(testCreator, nil, 1, 0)
	recovered.Store(false)
	check(testCreator, ErrNotFound, 1, 1)
	c.Forget(testCreator)
	check(testCreator, ErrNotFound, 1, 1)
	c.Configure("sessionid=synthetic", 0)
	check(testCreator, ErrNotFound, 1, 1)
}

func TestDirectWebNotFoundNeedsOnlyOneRequest(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if !strings.Contains(r.URL.Path, "api-live") {
			t.Error("direct web result switched to webcast")
		}
		w.Write([]byte(`{"statusCode":10202}`))
	})
	for range 3 {
		if _, err := c.Check(t.Context(), testCreator); !errors.Is(err, ErrNotFound) || calls.Swap(0) != 1 {
			t.Fatal("direct web result should end discovery", err)
		}
	}
}

func TestMissingFallbackPreservesKnownLiveAndExplicitDenial(t *testing.T) {
	for _, tt := range []struct {
		body string
		want error
	}{
		{`{"statusCode":0,"data":{"liveRoom":{"status":2}}}`, ErrUnavailable},
		{`{"statusCode":4003110}`, ErrAccess},
	} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "api-live") {
				w.Write([]byte(tt.body))
				return
			}
			w.Write([]byte(`{"status_code":0,"data":{}}`))
		})
		s, err := c.Check(t.Context(), testCreator)
		if !errors.Is(err, tt.want) || errors.Is(err, ErrNotFound) || s.Live != (tt.want == ErrUnavailable) {
			t.Fatalf("empty fallback overrode web result: live=%t, err=%v", s.Live, err)
		}
	}
}

func TestWebForbiddenSwitchesDiscoveryAcrossStreamers(t *testing.T) {
	var calls atomic.Int32
	var webAvailable atomic.Bool
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.Contains(r.URL.Path, "api-live") {
			if !webAvailable.Load() {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			json.NewEncoder(w).Encode(webFixture(t, 4))
			return
		}
		if webAvailable.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		if r.URL.Query().Get("unique_id") == testOtherCreator {
			w.Write([]byte(`{"status_code":0,"data":{"status":2,"stream_url":{"flv_pull_url":{"HD1":"https://media.example.invalid/live.flv"}}}}`))
			return
		}
		w.Write([]byte(`{"status_code":30003}`))
	})
	check := func(id string, live bool, requests int32) {
		t.Helper()
		s, err := c.Check(t.Context(), id)
		got := calls.Swap(0)
		if err != nil || s.Live != live || (len(s.Sources) > 0) != live || got != requests {
			t.Fatalf("%s: live=%t, sources=%d, requests=%d, err=%v", id, s.Live, len(s.Sources), got, err)
		}
	}
	check(testCreator, false, 2)
	check(testOtherCreator, true, 1)
	check(testCreator, false, 1)
	webAvailable.Store(true)
	check(testCreator, false, 2)
	check(testOtherCreator, false, 1)
}

func TestPreferredWebcastPreservesLiveAndAccessFailures(t *testing.T) {
	for _, tt := range []struct {
		body    string
		live    bool
		wantErr error
	}{
		{`{"status_code":0,"data":{"status":2}}`, true, ErrUnavailable},
		{`{"status_code":4003110}`, false, ErrAccess},
	} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "api-live") {
				json.NewEncoder(w).Encode(webFixture(t, 4))
				return
			}
			w.Write([]byte(tt.body))
		})
		c.webcastFirst = true
		s, err := c.Check(t.Context(), testCreator)
		if !errors.Is(err, tt.wantErr) || s.Live != tt.live || !c.webcastFirst {
			t.Fatalf("offline fallback overrode webcast result: live=%t, err=%v", s.Live, err)
		}
	}
}

func TestFinishedFallbackDoesNotOverrideKnownLivePresence(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "api-live") {
			w.Write([]byte(`{"statusCode":0,"data":{"liveRoom":{"status":2}}}`))
			return
		}
		w.Write([]byte(`{"status_code":30003}`))
	})
	s, err := c.Check(context.Background(), testCreator)
	if !s.Live || !errors.Is(err, ErrUnavailable) {
		t.Fatal("contradictory fallback incorrectly marked a live room offline", s.Live, err)
	}
}

func TestFinishedFallbackDoesNotHidePrimaryAccessFailure(t *testing.T) {
	for _, status := range []int{http.StatusOK, http.StatusUnauthorized} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
			if strings.Contains(r.URL.Path, "api-live") {
				w.WriteHeader(status)
				if status == http.StatusOK {
					w.Write([]byte(`{"statusCode":4003110}`))
				}
				return
			}
			w.Write([]byte(`{"status_code":30003}`))
		})
		_, err := c.Check(context.Background(), testCreator)
		if !errors.Is(err, ErrAccess) {
			t.Fatalf("finished fallback hid an explicit access failure (HTTP %d)", status)
		}
	}
}

func TestUnknownRoomStatesRemainErrorsWithNumericDiagnostics(t *testing.T) {
	for _, body := range []string{
		`{"statusCode":0,"data":{"liveRoom":{"status":99}}}`,
		`{"statusCode":99999}`,
	} {
		c := testClient(t, func(w http.ResponseWriter, r *http.Request) { w.Write([]byte(body)) })
		_, err := c.Check(context.Background(), testCreator)
		if !errors.Is(err, ErrBlocked) || !strings.Contains(err.Error(), "99") || strings.Contains(err.Error(), "access may") {
			t.Fatal("unknown response lost its diagnostic code or implied a block", err)
		}
	}
}
