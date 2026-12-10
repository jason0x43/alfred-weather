package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

var owIconNames = map[string]string{
	"01d": "clear",
	"01n": "nt_clear",
	"02d": "partlycloudy",
	"02n": "nt_partlycloudy",
	"03d": "cloudy",
	"03n": "nt_cloudy",
	"04d": "mostlycloudy",
	"04n": "nt_mostlycloudy",
	"09d": "rain",
	"09n": "nt_rain",
	"10d": "rain",
	"10n": "nt_rain",
	"11d": "tstorms",
	"11n": "nt_tstorms",
	"13d": "snow",
	"13n": "nt_snow",
	"50d": "hazy",
	"50n": "nt_hazy",
}

const (
	owAPI            = "https://api.openweathermap.org/data/4.0/onecall"
	owDailyCount     = 8
	owHourlyCount    = 48
	owHourlyPageSize = 20
)

// OpenWeather is a weather service handle
type OpenWeather struct {
	apiKey string
}

type owCondition struct {
	Description string `json:"description"`
	Icon        string `json:"icon"`
}

type owCurrent struct {
	Data []struct {
		Time         int64         `json:"dt"`
		Temp         temperature   `json:"temp"`
		ApparentTemp temperature   `json:"feels_like"`
		Humidity     float64       `json:"humidity"`
		Weather      []owCondition `json:"weather"`
	} `json:"data"`
}

type owDaily struct {
	Data []struct {
		Time int64 `json:"dt"`
		Temp struct {
			Min temperature `json:"min"`
			Max temperature `json:"max"`
		} `json:"temp"`
		SunsetTime  int64         `json:"sunset"`
		SunriseTime int64         `json:"sunrise"`
		Weather     []owCondition `json:"weather"`
		Precip      float64       `json:"pop"`
	} `json:"data"`
}

type owHourly struct {
	Data []struct {
		Time         int64         `json:"dt"`
		Temp         temperature   `json:"temp"`
		ApparentTemp temperature   `json:"feels_like"`
		Weather      []owCondition `json:"weather"`
		Precip       float64       `json:"pop"`
	} `json:"data"`
	Next string `json:"next"`
}

// NewOpenWeather returns a new OpenWeather handle
func NewOpenWeather(apiKey string) OpenWeather {
	return OpenWeather{apiKey: apiKey}
}

// Forecast returns the forecast for a given location
func (f *OpenWeather) Forecast(l Location) (Weather, error) {
	dlog.Printf("getting forecast for %#v", l)

	lat := fmt.Sprintf("%f", l.Latitude)
	lon := fmt.Sprintf("%f", l.Longitude)
	query := url.Values{
		"lat":   {lat},
		"lon":   {lon},
		"appid": {f.apiKey},
		"units": {"metric"},
	}

	var current owCurrent
	if err := getOWData("current", query, &current); err != nil {
		return Weather{}, err
	}
	if len(current.Data) == 0 {
		return Weather{}, fmt.Errorf("OpenWeather returned no current conditions")
	}

	query.Set("cnt", strconv.Itoa(owDailyCount))
	var daily owDaily
	if err := getOWData("timeline/1day", query, &daily); err != nil {
		return Weather{}, err
	}
	if len(daily.Data) == 0 {
		return Weather{}, fmt.Errorf("OpenWeather returned no daily forecast")
	}

	hourly, err := getOWHourly(query)
	if err != nil {
		return Weather{}, err
	}

	var weather Weather
	weather.URL = fmt.Sprintf("https://weather-maps.openweathermap.org/?basemap=map&cities=true&layer=temperature&lat=%s&lon=%s&zoom=8", lat, lon)

	c := current.Data[0]
	weather.Current.Summary, weather.Current.Icon = owSummary(c.Weather)
	weather.Current.Humidity = c.Humidity
	weather.Current.Temp = c.Temp
	weather.Current.ApparentTemp = c.ApparentTemp
	weather.Current.Time = time.Unix(c.Time, 0)

	for i, d := range daily.Data {
		if i == owDailyCount {
			break
		}
		summary, icon := owSummary(d.Weather)
		weather.Daily = append(weather.Daily, dailyForecast{
			Date:     time.Unix(d.Time, 0),
			Icon:     icon,
			Summary:  summary,
			HighTemp: d.Temp.Max,
			LowTemp:  d.Temp.Min,
			Sunrise:  owSunTime(d.SunriseTime),
			Sunset:   owSunTime(d.SunsetTime),
			Precip:   int(math.Round(d.Precip * 100)),
		})
	}

	weather.Hourly = hourly
	return weather, nil
}

func getOWHourly(query url.Values) ([]hourlyForecast, error) {
	var forecast []hourlyForecast
	var start, lastTime int64
	for {
		count := owHourlyCount - len(forecast)
		if count > owHourlyPageSize {
			count = owHourlyPageSize
		}
		query.Set("cnt", strconv.Itoa(count))
		var page owHourly
		if err := getOWData("timeline/1h", query, &page); err != nil {
			return nil, err
		}

		previousCount := len(forecast)
		for _, d := range page.Data {
			if d.Time <= lastTime {
				continue
			}
			summary, icon := owSummary(d.Weather)
			forecast = append(forecast, hourlyForecast{
				Time:         time.Unix(d.Time, 0),
				Icon:         icon,
				Summary:      summary,
				Temp:         d.Temp,
				ApparentTemp: d.ApparentTemp,
				Precip:       int(math.Round(d.Precip * 100)),
			})
			lastTime = d.Time
			if len(forecast) == owHourlyCount {
				return forecast, nil
			}
		}
		if page.Next == "" && len(forecast) > 0 {
			return forecast, nil
		}
		if len(forecast) == previousCount {
			return nil, fmt.Errorf("OpenWeather returned no new hourly forecast records")
		}

		// Reuse the cursor with the original endpoint and query so every page
		// uses the same location, credentials, and units.
		nextURL, err := url.Parse(page.Next)
		if err != nil {
			return nil, fmt.Errorf("OpenWeather returned an invalid hourly pagination link")
		}
		nextStart, err := strconv.ParseInt(nextURL.Query().Get("start"), 10, 64)
		if err != nil || nextStart <= start {
			return nil, fmt.Errorf("OpenWeather returned an invalid hourly pagination timestamp")
		}
		start = nextStart
		query.Set("start", strconv.FormatInt(start, 10))
	}
}

func getOWData(endpoint string, query url.Values, data interface{}) error {
	dlog.Printf("getting OpenWeather %s", endpoint)
	resp, err := client.Get(owAPI + "/" + endpoint + "?" + query.Encode())
	if err != nil {
		// The outer HTTP error contains the request URL and API key.
		if requestErr, ok := err.(*url.Error); ok {
			err = requestErr.Err
		}
		return fmt.Errorf("OpenWeather %s: %w", endpoint, err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
		if err := json.NewDecoder(resp.Body).Decode(data); err != nil {
			return fmt.Errorf("OpenWeather %s response: %w", endpoint, err)
		}
		return nil
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("OpenWeather %s returned HTTP %d. Check your API key and One Call subscription", endpoint, resp.StatusCode)
	default:
		return fmt.Errorf("OpenWeather %s returned HTTP %d", endpoint, resp.StatusCode)
	}
}

func owSummary(conditions []owCondition) (description, icon string) {
	if len(conditions) == 0 {
		return "Unknown conditions", ""
	}
	c := conditions[0]
	return c.Description, fromOWIconName(c.Icon)
}

func owSunTime(timestamp int64) time.Time {
	if timestamp == 0 {
		return time.Time{}
	}
	return time.Unix(timestamp, 0)
}

func fromOWIconName(name string) string {
	if n, ok := owIconNames[name]; ok {
		return n
	}
	return name
}
