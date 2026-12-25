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
		s, err := c.Check(context.Background(), "demo_creator")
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
		s, err := c.Check(context.Background(), "demo_creator")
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
			s, err := c.Check(t.Context(), "demo_creator")
			if !errors.Is(err, tt.wantErr) || s.Live != tt.live || (len(s.Sources) > 0) != tt.live {
				t.Fatalf("live=%t, sources=%d, err=%v", s.Live, len(s.Sources), err)
			}
			// Only a conclusive fallback should suppress the next web request.
			wantWebCalls := int32(1)
			if tt.wantErr != nil {
				wantWebCalls++
			}
			_, err = c.Check(t.Context(), "another_demo")
			if !errors.Is(err, tt.wantErr) || webCalls.Load() != wantWebCalls {
				t.Fatalf("web requests=%d, err=%v", webCalls.Load(), err)
			}
		})
	}
}

func TestWebForbiddenSwitchesDiscoveryAcrossStreamers(t *testing.T) {
	var calls atomic.Int32
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if strings.Contains(r.URL.Path, "api-live") {
			switch r.URL.Query().Get("uniqueId") {
			case "first_demo", "second_demo", "live_demo":
				w.WriteHeader(http.StatusForbidden)
				return
			}
			json.NewEncoder(w).Encode(webFixture(t, 4))
			return
		}
		switch r.URL.Query().Get("unique_id") {
		case "first_demo", "second_demo":
			w.Write([]byte(`{"status_code":30003}`))
		case "live_demo":
			w.Write([]byte(`{"status_code":0,"data":{"status":2,"stream_url":{"flv_pull_url":{"HD1":"https://media.example.invalid/live.flv"}}}}`))
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	})
	for _, tt := range []struct {
		id    string
		live  bool
		calls int32
	}{
		{"first_demo", false, 2}, // Web refused, webcast confirmed offline.
		{"second_demo", false, 1},
		{"live_demo", true, 1},
		{"recovery_demo", false, 2}, // Webcast failed, web recovered.
		{"another_demo", false, 1},
	} {
		s, err := c.Check(t.Context(), tt.id)
		got := calls.Swap(0)
		if err != nil || s.Live != tt.live || (len(s.Sources) > 0) != tt.live || got != tt.calls {
			t.Fatalf("%s: live=%t, sources=%d, requests=%d, err=%v", tt.id, s.Live, len(s.Sources), got, err)
		}
	}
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
		s, err := c.Check(t.Context(), "demo_creator")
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
	s, err := c.Check(context.Background(), "demo_creator")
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
		_, err := c.Check(context.Background(), "demo_creator")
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
		_, err := c.Check(context.Background(), "demo_creator")
		if !errors.Is(err, ErrBlocked) || !strings.Contains(err.Error(), "99") || strings.Contains(err.Error(), "access may") {
			t.Fatal("unknown response lost its diagnostic code or implied a block", err)
		}
	}
}
