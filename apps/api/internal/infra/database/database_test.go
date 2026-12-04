package infradatabase

import (
	"testing"
	"time"

	infraconfig "FeedCore/internal/infra/config"
)

func TestResolvePoolSettingsDefaultsKeepIdleEqualToOpen(t *testing.T) {
	settings, err := resolvePoolSettings(infraconfig.DatabaseConfig{})
	if err != nil {
		t.Fatalf("resolve pool settings: %v", err)
	}
	if settings.MaxOpenConns != defaultMaxOpenConns || settings.MaxIdleConns != defaultMaxOpenConns {
		t.Fatalf("want open=idle=%d, got open=%d idle=%d", defaultMaxOpenConns, settings.MaxOpenConns, settings.MaxIdleConns)
	}
	if settings.ConnMaxIdleTime != defaultConnMaxIdleTime || settings.ConnMaxLifetime != defaultConnMaxLifetime {
		t.Fatalf("unexpected durations: %+v", settings)
	}
}

func TestResolvePoolSettingsUsesConfiguredValues(t *testing.T) {
	settings, err := resolvePoolSettings(infraconfig.DatabaseConfig{
		MaxOpenConns:    80,
		MaxIdleConns:    40,
		ConnMaxIdleTime: "90s",
		ConnMaxLifetime: "1h",
	})
	if err != nil {
		t.Fatalf("resolve pool settings: %v", err)
	}
	want := poolSettings{MaxOpenConns: 80, MaxIdleConns: 40, ConnMaxIdleTime: 90 * time.Second, ConnMaxLifetime: time.Hour}
	if settings != want {
		t.Fatalf("want %+v, got %+v", want, settings)
	}
}

func TestResolvePoolSettingsCapsIdleAtOpen(t *testing.T) {
	settings, err := resolvePoolSettings(infraconfig.DatabaseConfig{MaxOpenConns: 20, MaxIdleConns: 100})
	if err != nil {
		t.Fatalf("resolve pool settings: %v", err)
	}
	if settings.MaxIdleConns != 20 {
		t.Fatalf("want idle capped at 20, got %d", settings.MaxIdleConns)
	}
}

func TestResolvePoolSettingsRejectsBadDuration(t *testing.T) {
	if _, err := resolvePoolSettings(infraconfig.DatabaseConfig{ConnMaxIdleTime: "five minutes"}); err == nil {
		t.Fatal("want error for invalid duration")
	}
}
