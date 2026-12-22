package config

import (
	"reflect"
	"testing"
)

func TestFeatureFlagsFromEnv(t *testing.T) {
	t.Setenv("XINGYU_FEATURES", "")
	cfg := Load()
	if len(cfg.FeatureFlags) != 6 {
		t.Fatalf("default flags = %v, want 6 flags", cfg.FeatureFlags)
	}

	t.Setenv("XINGYU_FEATURES", "conv_tasks, conv_delete")
	cfg = Load()
	if !reflect.DeepEqual(cfg.FeatureFlags, []string{"conv_tasks", "conv_delete"}) {
		t.Fatalf("flags = %v, want [conv_tasks conv_delete]", cfg.FeatureFlags)
	}

	t.Setenv("XINGYU_FEATURES", "none")
	cfg = Load()
	if !reflect.DeepEqual(cfg.FeatureFlags, []string{"none"}) {
		t.Fatalf("flags = %v, want [none]", cfg.FeatureFlags)
	}
}
