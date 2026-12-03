// Package config reads the exact same environment variables the Java service
// used (application.properties + the hardcoded @FeignClient URLs), so this
// drop-in replacement needs zero changes to whatever's already set on Render.
package config

import "os"

type Config struct {
	Port string // server.port=8080

	ClerkJWKSURL string // clerk.jwks-url
	ClerkIssuer  string // clerk.issuer

	// internal.service-secret — stamped on every outgoing downstream call
	// (see internal/downstream) and required on every incoming /internal/**
	// call (see internal/internalauth). Shared with lumo-user-svc and
	// lumo-payments-svc.
	InternalSecret string

	GrafanaEnabled  bool
	GrafanaEndpoint string
	GrafanaAuth     string

	// Downstream base URLs — default to the exact URLs the Java
	// @FeignClient annotations hardcoded, overridable for local dev the
	// same way those interfaces had a commented-out localhost alternative.
	MoviesSvcURL               string
	MoviesGeneratorURL         string
	MoviesGeneratorByActorsURL string
	SeriesSvcURL               string
	UserSvcURL                 string
	PaymentsSvcURL             string

	// PaymentsEnabled (PAYMENTS_ENABLED=true) turns on keep-alive pings to
	// lumo-payments-svc. Off by default: the payments feature is dormant and
	// the service isn't running, so the pings only failed every 2 minutes
	// and flooded the logs/Sentry. The /payments/* proxy routes stay
	// registered either way.
	PaymentsEnabled bool

	// Keep-alive-only targets (see internal/heartbeat.StartKeepAlive) — the
	// gateway never proxies to either of these, it just pings them so
	// Render's free tier doesn't put them to sleep.
	SelfURL                 string // this gateway's own public URL
	SubtitlesTakerURL       string // lumo-movies-subtitles-taker-svc (my-app calls it directly)
	SeriesSubtitlesTakerURL string // lumo-series-subtitles-taker-svc (my-app calls it directly)
	CloudMoviesSubtitlesURL string // cloud-movies-subtitles-generators (worker: BG subtitles from OpenSubtitles/Subdl)
	CloudSeriesSubtitlesURL string // cloud-series-subtitles-generators (same, for series episodes)
}

func Load() Config {
	return Config{
		Port: envOr("PORT", "8080"),

		ClerkJWKSURL: os.Getenv("CLERK_JWKS_URL"),
		ClerkIssuer:  os.Getenv("CLERK_ISSUER"),

		InternalSecret: os.Getenv("INTERNAL_SERVICE_SECRET"),

		GrafanaEnabled:  os.Getenv("GRAFANA_OTLP_ENABLED") == "true",
		GrafanaEndpoint: os.Getenv("GRAFANA_OTLP_ENDPOINT"),
		GrafanaAuth:     os.Getenv("GRAFANA_OTLP_AUTH"),
		// aiude
		MoviesSvcURL:               envOr("MOVIES_SVC_URL", "https://lumo-movies-svc.onrender.com"),                                     //    http://localhost:8081
		MoviesGeneratorURL:         envOr("MOVIES_GENERATOR_URL", "https://lumo-movies-generator.onrender.com"),                         // http://localhost:8888
		MoviesGeneratorByActorsURL: envOr("MOVIES_GENERATOR_BY_ACTORS_URL", "https://new-lumo-movies-generator-by-actors.onrender.com"), // http://localhost:9999
		SeriesSvcURL:               envOr("SERIES_SVC_URL", "https://lumo-series-svc.onrender.com"),                                     // http://localhost:8082
		UserSvcURL:                 envOr("USER_SVC_URL", "https://lumo-new-user-svc.onrender.com"),                                     // http://localhost:8083
		PaymentsSvcURL:             envOr("PAYMENTS_SVC_URL", "https://lumo-payments-svc.onrender.com"),                                 // http://localhost:8084
		PaymentsEnabled:            os.Getenv("PAYMENTS_ENABLED") == "true",

		SelfURL:                 envOr("SELF_URL", "https://lumo-api-gateway.onrender.com"),
		SubtitlesTakerURL:       envOr("SUBTITLES_TAKER_URL", "https://lumo-movies-subtitles-taker-svc.onrender.com"),
		SeriesSubtitlesTakerURL: envOr("SERIES_SUBTITLES_TAKER_URL", "https://lumo-series-subtitles-taker-svc.onrender.com"),
		CloudMoviesSubtitlesURL: envOr("CLOUD_MOVIES_SUBTITLES_URL", "https://cloud-movies-subtitles-generators.onrender.com"),
		CloudSeriesSubtitlesURL: envOr("CLOUD_SERIES_SUBTITLES_URL", "https://cloud-series-subtitles-generators.onrender.com"),
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
