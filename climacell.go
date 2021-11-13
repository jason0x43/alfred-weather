package main

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"time"
)

var ccIconNames = map[int]string{
	1000: "clear",
	1100: "mostlysunny",
	1101: "partlycloudy",
	1102: "mostlycloudy",
	1001: "cloudy",
	2000: "fog",
	2100: "hazy",
	4000: "rain",
	4200: "rain",
	4001: "rain",
	4201: "rain",
	8000: "tstorms",
	5001: "flurries",
	5100: "snow",
	5000: "snow",
	5101: "snow",
	7102: "sleet",
	7000: "sleet",
	7101: "sleet",
	6000: "sleet",
	6200: "sleet",
	6001: "sleet",
	6201: "sleet",
}

var ccDescriptions = map[int]string{
	1000: "Clear",
	1100: "Mostly sunny",
	1101: "Partly cloudy",
	1102: "Mostly cloudy",
	1001: "Cloudy",
	2000: "Fog",
	2100: "Light fog",
	4000: "Drizzle",
	4200: "Light rain",
	4001: "Rain",
	4201: "Heavy rain",
	8000: "Thunderstorms",
	5001: "Flurries",
	5100: "Light snow",
	5000: "Snow",
	5101: "Heavy snow",
	7102: "Light sleet",
	7000: "Sleet",
	7101: "Heavy sleet",
	6000: "Freezing drizzle",
	6200: "Light freezing rain",
	6001: "Freezing rain",
	6201: "Heavy freezing rain",
}

const ccAPI = "https://api.tomorrow.io/v4"

const ccUnits = "metric"

// ClimaCell is a weather service handle
type ClimaCell struct {
	apiKey string
}

type ccFloatValue struct {
	Value float64 `json:"value"`
	Units string  `json:"units"`
}

type ccIntValue struct {
	Value int    `json:"value"`
	Units string `json:"units"`
}

type ccStringValue struct {
	Value string `json:"value"`
}

type ccCurrent struct {
	startTime string
	values    struct {
		humidity            float64
		temperature         float64
		temperatureApparent float64
		weatherCode         int
	}
}

type ccCurrentResponse struct {
	data struct {
		timelines []struct {
			endTime   string
			intervals []ccCurrent
		}
	}
}

type ccDaily struct {
	Temp []struct {
		Time string       `json:"observation_time"`
		Min  ccFloatValue `json:"min"`
		Max  ccFloatValue `json:"max"`
	} `json:"temp"`
	PrecipProbability ccIntValue `json:"precipitation_probability"`
	ApparentTemp      []struct {
		Time string       `json:"observation_time"`
		Min  ccFloatValue `json:"min"`
		Max  ccFloatValue `json:"max"`
	} `json:"feels_like"`
	SunriseTime ccStringValue `json:"sunrise"`
	SunsetTime  ccStringValue `json:"sunset"`
	Date        ccStringValue `json:"observation_time"`
	WeatherCode ccStringValue `json:"weather_code"`
}

type ccDailyResponse struct {
	data struct {
		timelines []struct {
			endTime   string
			intervals []ccDaily
		}
	}
}


type ccHourly struct {
	StartTime string `json:"startTime"`
	Values    struct {
		PrecipProbability   float64 `json:"precipitationProbability"`
		Temperature         float64 `json:"temperature"`
		TemperatureApparent float64 `json:"temperatureApparent"`
		WeatherCode         int     `json:"weatherCode"`
	} `json:"values"`
}

// NewClimaCell returns a new ClimaCell handle
func NewClimaCell(apiKey string) ClimaCell {
	return ClimaCell{apiKey: apiKey}
}

// Forecast returns the forecast for a given location
func (f *ClimaCell) Forecast(l Location) (weather Weather, err error) {
	dlog.Printf("getting forecast for %#v", l)

	hourly, err := f.HourlyForecast(l)
	if err != nil {
		return
	}

	daily, err := f.DailyForecast(l)
	if err != nil {
		return
	}

	current, err := f.CurrentConditions(l)
	if err != nil {
		return
	}

	weather.URL = fmt.Sprintf("%s?lat=%f&lon=%f&units=%s", ccAPI, l.Latitude, l.Longitude, ccUnits)

	weather.Current.Summary = ccDescriptions[current.values.weatherCode]
	weather.Current.Icon = ccIconNames[current.values.weatherCode]
	weather.Current.Humidity = current.values.humidity
	weather.Current.Temp = temperature(current.values.temperature)
	weather.Current.ApparentTemp = temperature(current.values.temperatureApparent)

	for _, d := range daily {
		highTemp := d.Temp[0].Max.Value
		if d.Temp[0].Max.Units == "" {
			highTemp = d.Temp[1].Max.Value
		}
		lowTemp := d.Temp[0].Min.Value
		if d.Temp[0].Min.Units == "" {
			lowTemp = d.Temp[1].Min.Value
		}

		f := dailyForecast{
			Date:     parseDate(d.Date.Value),
			Icon:     ccIconNames[d.WeatherCode.Value],
			Summary:  ccDescriptions[d.WeatherCode.Value],
			HighTemp: temperature(highTemp),
			LowTemp:  temperature(lowTemp),
			Sunrise:  parseTime(d.SunriseTime.Value),
			Sunset:   parseTime(d.SunsetTime.Value),
			Precip:   d.PrecipProbability.Value,
		}
		weather.Daily = append(weather.Daily, f)

		dlog.Printf("initialized precip to %d\n", f.Precip)
	}

	for _, d := range hourly {
		f := hourlyForecast{
			Time:         parseTime(d.StartTime),
			Icon:         ccIconNames[d.Values.WeatherCode],
			Summary:      ccDescriptions[d.Values.WeatherCode],
			Temp:         temperature(d.Values.Temperature),
			ApparentTemp: temperature(d.Values.TemperatureApparent),
			Precip:       int(math.Round(d.Values.PrecipProbability)),
		}
		weather.Hourly = append(weather.Hourly, f)
	}

	return
}

func (f *ClimaCell) DailyForecast(l Location) (data []ccDaily, err error) {
	dlog.Printf("getting daily forecast for %#v", l)

	query := url.Values{}
	query.Set("location", fmt.Sprintf("%f,%f", l.Latitude, l.Longitude))
	query.Set("apikey", f.apiKey)
	query.Set("units", ccUnits)
	query.Set("timesteps", "1h")
	query.Set("fields", "temperature,temperatureApparent,precipitationProbability,weatherCode,sunriseTime,sunsetTime")

	url := fmt.Sprintf("%s/timelines?%s", ccAPI, query.Encode())

	var request *http.Request
	if request, err = http.NewRequest("GET", url, nil); err != nil {
		return
	}

	var resp *http.Response
	if resp, err = client.Do(request); err != nil {
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return data, fmt.Errorf(resp.Status)
	}

	err = json.NewDecoder(resp.Body).Decode(&data)
	return
}

func (f *ClimaCell) HourlyForecast(l Location) (data []ccHourly, err error) {
	dlog.Printf("getting hourly forecast for %#v", l)

	query := url.Values{}
	query.Set("location", fmt.Sprintf("%f,%f", l.Latitude, l.Longitude))
	query.Set("apikey", f.apiKey)
	query.Set("units", ccUnits)
	query.Set("timesteps", "1h")
	query.Set("fields", "temperature,temperatureApparent,precipitationProbability,weatherCode")

	url := fmt.Sprintf("%s/timelines?%s", ccAPI, query.Encode())

	var request *http.Request
	if request, err = http.NewRequest("GET", url, nil); err != nil {
		return
	}

	var resp *http.Response
	if resp, err = client.Do(request); err != nil {
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return data, fmt.Errorf(resp.Status)
	}

	err = json.NewDecoder(resp.Body).Decode(&data)
	return
}

func (f *ClimaCell) CurrentConditions(l Location) (data ccCurrent, err error) {
	dlog.Printf("getting current conditions for %#v", l)

	query := url.Values{}
	query.Set("location", fmt.Sprintf("%f,%f", l.Latitude, l.Longitude))
	query.Set("apikey", f.apiKey)
	query.Set("units", ccUnits)
	query.Set("timesteps", "1h")
	query.Set("fields", "temperature,temperatureApparent,weatherCode,humidity")

	url := fmt.Sprintf("%s/timelines?%s", ccAPI, query.Encode())

	dlog.Printf("getting URL %s", url)

	var request *http.Request
	if request, err = http.NewRequest("GET", url, nil); err != nil {
		return
	}

	var resp *http.Response
	if resp, err = client.Do(request); err != nil {
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 400 {
		return data, fmt.Errorf(resp.Status)
	}

	err = json.NewDecoder(resp.Body).Decode(&data)
	return
}

func parseTime(timeStr string) time.Time {
	loc := time.Now().Location()
	date, _ := time.Parse(time.RFC3339, timeStr)
	return date.In(loc)
}

func parseDate(dateStr string) time.Time {
	date, _ := time.Parse("2006-01-02", dateStr)
	return date
}
