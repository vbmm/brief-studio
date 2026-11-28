package modelapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

const testKey = "synthetic-noncredential-fixture"

type transportFunc func(*http.Request) (*http.Response, error)

func (f transportFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testClient(f transportFunc) *Client {
	client := New()
	client.http.Transport = f
	return client
}

func wire(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func checkRequest(t *testing.T, r *http.Request, p Provider, method, endpoint string) {
	t.Helper()
	if r.Method != method || r.URL.Scheme+"://"+r.URL.Host+r.URL.Path != endpoint || r.URL.User != nil ||
		strings.Contains(r.URL.String(), testKey) {
		t.Fatalf("unexpected %s request shape", p)
	}
	if p == Claude {
		if r.Header.Get("Authorization") != "Bearer "+testKey || r.Header.Get("anthropic-version") != claudeVersion ||
			r.Header.Get("x-goog-api-key") != "" || r.Header.Get("x-api-key") != "" {
			t.Fatal("incorrect Claude header authentication")
		}
	} else if r.Header.Get("x-goog-api-key") != testKey || r.Header.Get("Authorization") != "" {
		t.Fatal("incorrect Gemini header authentication")
	}
}

func TestClaudeCatalogPages(t *testing.T) {
	calls := 0
	client := testClient(func(r *http.Request) (*http.Response, error) {
		checkRequest(t, r, Claude, http.MethodGet, claudeBase+"/models")
		calls++
		if r.URL.Query().Get("limit") != strconv.Itoa(pageSize) {
			t.Fatal("missing bounded Claude page size")
		}
		switch calls {
		case 1:
			if r.URL.Query().Get("after_id") != "" {
				t.Fatal("unexpected first-page cursor")
			}
			return wire(200, `{"data":[
				{"id":"claude-sonnet-5","display_name":"  Claude Sonnet 5  ","lifecycle":"active"},
				{"id":"claude-retired","display_name":"Retired","lifecycle":"retired"}
			],"has_more":true,"last_id":"claude-retired"}`), nil
		case 2:
			if r.URL.Query().Get("after_id") != "claude-retired" {
				t.Fatal("Claude cursor not preserved")
			}
			return wire(200, `{"data":[
				{"id":"claude-sonnet-5","display_name":"Duplicate"},
				{"id":"claude-opus-5-5","display_name":"`+testKey+`"},
				{"id":"claude-bad/model","display_name":"Invalid"}
			],"has_more":false,"last_id":null}`), nil
		default:
			t.Fatal("unexpected additional catalog request")
			return nil, nil
		}
	})
	want := []Model{{"claude-sonnet-5", "Claude Sonnet 5"}, {"claude-opus-5-5", "claude-opus-5-5"}}
	models, err := client.Models(context.Background(), Claude, testKey)
	if err != nil || !reflect.DeepEqual(models, want) || calls != 2 {
		t.Fatalf("unexpected sanitized catalog: %+v, %v", models, err)
	}
}

func TestGeminiCatalogRequiresTextGeneration(t *testing.T) {
	const cursor = "cursor+/=&"
	calls := 0
	client := testClient(func(r *http.Request) (*http.Response, error) {
		checkRequest(t, r, Gemini, http.MethodGet, geminiBase+"/models")
		calls++
		if r.URL.Query().Get("pageSize") != strconv.Itoa(pageSize) {
			t.Fatal("missing bounded Gemini page size")
		}
		switch calls {
		case 1:
			return wire(200, `{"models":[
				{"name":"models/gemini-4-neon","displayName":"Gemini 4 Neon","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-3.1-flash-image","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-nano-banana-2.1","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-3.8-flash-lite-tts","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-3.5-transcribe","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-omni-1.2-flash","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-robotics-er","supportedGenerationMethods":["generateContent"]},
				{"name":"models/gemini-3.1-pro","supportedGenerationMethods":["countTokens"]},
				{"name":"tunedModels/gemini-custom","supportedGenerationMethods":["generateContent"]}
			],"nextPageToken":"`+cursor+`"}`), nil
		case 2:
			if r.URL.Query().Get("pageToken") != cursor {
				t.Fatal("opaque page token incorrectly encoded")
			}
			return wire(200, `{"models":[{"name":"models/gemini-3.5-flash-lite","supportedGenerationMethods":["generateContent"]}]}`), nil
		default:
			t.Fatal("unexpected additional catalog request")
			return nil, nil
		}
	})
	want := []Model{{"gemini-4-neon", "Gemini 4 Neon"}, {"gemini-3.5-flash-lite", "gemini-3.5-flash-lite"}}
	models, err := client.Models(context.Background(), Gemini, testKey)
	if err != nil || !reflect.DeepEqual(models, want) || calls != 2 {
		t.Fatalf("unexpected text catalog: %+v, %v", models, err)
	}
}

func TestCatalogStopsOnRepeatedTokenOrPageBudget(t *testing.T) {
	for _, duplicate := range []bool{true, false} {
		calls := 0
		client := testClient(func(r *http.Request) (*http.Response, error) {
			calls++
			next := "opaque"
			if !duplicate {
				next += strconv.Itoa(calls)
			}
			return wire(200, `{"models":[],"nextPageToken":"`+next+`"}`), nil
		})
		want := maxPages
		if duplicate {
			want = 2
		}
		models, err := client.Models(context.Background(), Gemini, testKey)
		if !errors.Is(err, ErrUnavailable) || models != nil || calls != want {
			t.Fatalf("catalog did not stop before presenting partial results: calls=%d err=%v", calls, err)
		}
	}
}

func TestGenerateSendsTextAndReturnsOnlyVisibleAnswer(t *testing.T) {
	const input = "Données à valider"
	const answer = `{"nq":{"view":"attente","watch":"confirmation"},"es":{"view":"attente","watch":"confirmation"}}`
	encodedAnswer, _ := json.Marshal(answer)
	for _, p := range []Provider{Claude, Gemini} {
		t.Run(string(p), func(t *testing.T) {
			calls := 0
			id := "claude-sonnet-5"
			endpoint := claudeBase + "/messages"
			if p == Gemini {
				id = "gemini-4-neon"
				endpoint = geminiBase + "/models/" + id + ":generateContent"
			}
			client := testClient(func(r *http.Request) (*http.Response, error) {
				checkRequest(t, r, p, http.MethodPost, endpoint)
				calls++
				raw, err := io.ReadAll(r.Body)
				if err != nil || strings.Contains(string(raw), testKey) || r.URL.RawQuery != "" ||
					r.Header.Get("Content-Type") != "application/json" || r.GetBody != nil {
					t.Fatal("unbounded, replayable or non-JSON request")
				}
				payload := string(raw)
				for _, expected := range []string{`"role":"user"`, input} {
					if !strings.Contains(payload, expected) {
						t.Fatal("prompt not sent to selected model")
					}
				}
				if p == Claude {
					if !strings.Contains(payload, `"model":"`+id+`"`) || !strings.Contains(payload, `"max_tokens":1024`) {
						t.Fatal("Claude model or output cap missing")
					}
					return wire(200, `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[
						{"type":"thinking","text":"hidden thought"},
						{"type":"text","text":`+string(encodedAnswer)+`}
					]}`), nil
				}
				if !strings.Contains(payload, `"responseMimeType":"application/json"`) || !strings.Contains(payload, `"maxOutputTokens":4096`) {
					t.Fatal("Gemini JSON response mode or output cap missing")
				}
				return wire(200, `{"candidates":[{"finishReason":"STOP","content":{"role":"model","parts":[
					{"thought":true,"text":"hidden thought"},
					{"text":`+string(encodedAnswer)+`}
				]}}]}`), nil
			})
			got, err := client.Respond(context.Background(), p, testKey, id, input)
			if err != nil || got != answer || calls != 1 {
				t.Fatal("request did not return exactly one visible answer")
			}
		})
	}
}

func TestAdapterFailureBoundaries(t *testing.T) {
	fullClaude := func(text string) string {
		value, _ := json.Marshal(text)
		return `{"type":"message","role":"assistant","stop_reason":"end_turn","content":[{"type":"text","text":` + string(value) + `}]}`
	}
	for _, tc := range []struct {
		name   string
		p      Provider
		status int
		body   string
		want   error
	}{
		{"auth", Claude, 401, testKey, ErrAuth},
		{"forbidden", Gemini, 403, testKey, ErrAuth},
		{"invalid-google-key", Gemini, 400, `{"error":{"message":"` + testKey + `","details":[{"reason":"API_KEY_INVALID"}]}}`, ErrAuth},
		{"ambiguous-bad-request", Gemini, 400, testKey, ErrUnavailable},
		{"billing", Claude, 402, testKey, ErrQuota},
		{"rate-limit", Gemini, 429, testKey, ErrQuota},
		{"overload", Claude, 529, testKey, ErrUnavailable},
		{"redirect", Gemini, 307, testKey, ErrUnavailable},
		{"truncation", Claude, 200, `{"type":"message","role":"assistant","stop_reason":"max_tokens","content":[{"type":"text","text":"partial"}]}`, ErrIncomplete},
		{"blocked", Gemini, 200, `{"promptFeedback":{"blockReason":"SAFETY"}}`, ErrIncomplete},
		{"nontext", Gemini, 200, `{"candidates":[{"finishReason":"STOP","content":{"parts":[{"inlineData":{"data":"bad"}}]}}]}`, ErrIncomplete},
		{"oversized wire", Gemini, 200, strings.Repeat("a", maxWire+1), ErrIncomplete},
		{"oversized output", Claude, 200, fullClaude(strings.Repeat("a", maxOutputBytes+1)), ErrIncomplete},
		{"reflected key", Claude, 200, fullClaude("es " + testKey), ErrIncomplete},
		{"bad JSON", Claude, 200, "{", ErrIncomplete},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := testClient(func(r *http.Request) (*http.Response, error) {
				calls++
				if calls > 1 {
					t.Fatal("generation was retried or followed a redirect")
				}
				resp := wire(tc.status, tc.body)
				resp.Header.Set("Location", "https://unrelated.invalid/")
				return resp, nil
			})
			id := "claude-sonnet-5"
			if tc.p == Gemini {
				id = "gemini-4-neon"
			}
			got, err := client.Respond(context.Background(), tc.p, testKey, id, "facts")
			if !errors.Is(err, tc.want) || got != "" || calls != 1 ||
				strings.Contains(err.Error(), testKey) {
				t.Fatal("unsafe output or incorrect failure classification")
			}
		})
	}
}

func TestKeysAndModelPathsFailBeforeNetwork(t *testing.T) {
	client := testClient(func(r *http.Request) (*http.Response, error) {
		t.Fatal("invalid input reached a network transport")
		return nil, nil
	})
	for _, key := range []string{"", "a b", "x\r\nheader", "clé", strings.Repeat("k", 4097)} {
		if ValidKey(key) {
			t.Fatal("unsupported credential wire format")
		}
		if _, err := client.Models(context.Background(), Gemini, key); !errors.Is(err, ErrAuth) {
			t.Fatal("expected invalid authentication without network")
		}
	}
	for _, model := range []string{"gemini-4-neon%2F..", "gemini-4-neon?key=abc", "models/gemini-4-neon",
		"gemini-4-neon:generateContent", "gemini-3.8-flash-tts"} {
		if _, err := client.Respond(context.Background(), Gemini, testKey, model, "facts"); !errors.Is(err, ErrUnavailable) {
			t.Fatal("unsafe or incompatible model path accepted")
		}
	}
}
