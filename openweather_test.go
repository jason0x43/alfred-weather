package main

import (
	"fmt"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestOpenWeatherForecast(t *testing.T) {
	const key = "test+key"
	const firstHour = 1777449600
	calls := 0
	mockOWTransport(t, func(r *http.Request) (int, string) {
		calls++
		q := r.URL.Query()
		if r.Method != http.MethodGet || r.URL.Scheme != "https" || r.URL.Host != "api.openweathermap.org" ||
			q.Get("appid") != key || q.Get("lat") != "51.500000" || q.Get("lon") != "-0.100000" || q.Get("units") != "metric" {
			t.Fatalf("unexpected request: %s %s", r.Method, r.URL)
		}
		switch r.URL.Path {
		case "/data/4.0/onecall/current":
			return http.StatusOK, `{"data":[{"dt":1777449371,"temp":14.2,"feels_like":13,"humidity":58,
				"weather":[{"description":"clear sky","icon":"01d"}]}]}`
		case "/data/4.0/onecall/timeline/1day":
			if q.Get("cnt") != "8" {
				t.Fatalf("daily count = %s, want 8", q.Get("cnt"))
			}
			return http.StatusOK, `{"data":[{"dt":1777460400,"sunrise":1777437375,"temp":{"min":7,"max":17},
				"pop":0.256,"weather":[{"description":"light rain","icon":"10d"}]}]}`
		case "/data/4.0/onecall/timeline/1h":
			start, count := q.Get("start"), q.Get("cnt")
			var offset, size int
			switch {
			case start == "" && count == "20":
				offset, size = 0, 20
			case start == strconv.Itoa(firstHour+20*3600) && count == "20":
				offset, size = 20, 20
			case start == strconv.Itoa(firstHour+40*3600) && count == "8":
				offset, size = 40, 8
			default:
				t.Fatalf("unexpected hourly pagination query: %v", q)
			}

			records := make([]string, 0, size)
			for i := offset; i < offset+size; i++ {
				records = append(records, fmt.Sprintf(
					`{"dt":%d,"temp":11,"feels_like":9,"pop":0.157,"weather":[{"description":"cloudy","icon":"03n"}]}`,
					firstHour+i*3600,
				))
			}
			// A cursor can omit units and include its own appid.
			next := fmt.Sprintf("%s/timeline/1h?cnt=20&start=%d&appid=placeholder", owAPI, firstHour+(offset+size)*3600)
			return http.StatusOK, fmt.Sprintf(`{"data":[%s],"next":%q}`, strings.Join(records, ","), next)
		default:
			t.Fatalf("unexpected endpoint: %s", r.URL.Path)
			return 0, ""
		}
	})

	originalConfig, originalCache, originalCacheFile := config, cache, cacheFile
	t.Cleanup(func() { config, cache, cacheFile = originalConfig, originalCache, originalCacheFile })
	cache.Time = time.Time{}
	cacheFile = filepath.Join(t.TempDir(), "cache.json")
	config = configStruct{
		Service:        serviceOpenWeather,
		OpenWeatherKey: key,
		Location:       Location{Name: "London", Latitude: 51.5, Longitude: -0.1},
		Units:          unitsMetric,
		TimeFormat:     TimeFormats[0],
	}

	_, w, err := getWeather("")
	if err != nil {
		t.Fatal(err)
	}
	if calls != 5 || len(w.Daily) != 1 || len(w.Hourly) != 48 {
		t.Fatalf("got %d calls, %d daily records, and %d hourly records", calls, len(w.Daily), len(w.Hourly))
	}
	if c := w.Current; c.Summary != "clear sky" || c.Icon != "clear" || c.Humidity != 58 ||
		c.Temp != 14.2 || c.ApparentTemp != 13 || c.Time.Unix() != 1777449371 {
		t.Errorf("unexpected current conditions: %+v", c)
	}
	if d := w.Daily[0]; d.Icon != "rain" || d.HighTemp != 17 || d.LowTemp != 7 ||
		d.Precip != 26 || d.Sunrise.Unix() != 1777437375 || !d.Sunset.IsZero() {
		t.Errorf("unexpected daily forecast: %+v", d)
	}
	if h := w.Hourly[47]; h.Icon != "nt_cloudy" || h.Temp != 11 || h.ApparentTemp != 9 ||
		h.Precip != 16 || !h.Time.Equal(time.Unix(firstHour+47*3600, 0)) {
		t.Errorf("unexpected final hourly forecast: %+v", h)
	}
	if !strings.HasPrefix(w.URL, "https://weather-maps.openweathermap.org/") || strings.Contains(w.URL, "appid") {
		t.Errorf("unexpected browser URL: %s", w.URL)
	}

	days, err := (DailyCommand{}).Items("", "")
	if err != nil || len(days) != 3 {
		t.Fatalf("daily command returned %d items, error %v", len(days), err)
	}
	if !strings.Contains(days[2].Subtitle, "☼") || strings.Contains(days[2].Subtitle, "☾") {
		t.Errorf("unexpected sunrise and sunset display: %q", days[2].Subtitle)
	}
	hours, err := (HourlyCommand{}).Items("", "")
	if err != nil || len(hours) != 49 {
		t.Fatalf("hourly command returned %d items, error %v", len(hours), err)
	}
	if calls != 5 {
		t.Errorf("forecast commands made %d calls, want 5 total with caching", calls)
	}
}

func TestOpenWeatherCurrentErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   string
	}{
		{"unauthorized", http.StatusUnauthorized, `{"message":"key=private-test-key"}`, "Check your API key and One Call subscription"},
		{"rate limited", http.StatusTooManyRequests, "", "HTTP 429"},
		{"missing data", http.StatusOK, `{"data":[]}`, "no current conditions"},
		{"invalid JSON", http.StatusOK, `{"data":`, "current response"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mockOWTransport(t, func(r *http.Request) (int, string) {
				if !strings.HasSuffix(r.URL.Path, "/current") {
					t.Fatalf("unexpected request after current conditions failed: %s", r.URL.Path)
				}
				return tc.status, tc.body
			})

			provider := NewOpenWeather("private-test-key")
			_, err := provider.Forecast(Location{})
			if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "private-test-key") {
				t.Fatalf("got error %v, want %q without the API key", err, tc.want)
			}
		})
	}
}

type owTestTransport func(*http.Request) (*http.Response, error)

func (f owTestTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

func mockOWTransport(t *testing.T, reply func(*http.Request) (int, string)) {
	t.Helper()
	original := client
	t.Cleanup(func() { client = original })
	client = &http.Client{Transport: owTestTransport(func(r *http.Request) (*http.Response, error) {
		status, body := reply(r)
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}
}
