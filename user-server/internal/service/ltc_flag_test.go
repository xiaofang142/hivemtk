package service

import "testing"

func TestEnvFlagEnabledDefaultsOff(t *testing.T) {
	offs := []string{"", " ", "0", "false", "FALSE", "no", "n", "off", "OFF"}
	for _, v := range offs {
		t.Setenv("FF_LTC_FLAG_TEST", v)
		if envFlagEnabled("FF_LTC_FLAG_TEST") {
			t.Errorf("env=%q 应判关（未显式打开的一律不接线）", v)
		}
	}

	ons := []string{"1", "true", "TRUE", "True", "yes", "y", "Y", "on", "On"}
	for _, v := range ons {
		t.Setenv("FF_LTC_FLAG_TEST", v)
		if !envFlagEnabled("FF_LTC_FLAG_TEST") {
			t.Errorf("env=%q 应判开", v)
		}
	}

	for _, v := range []string{"tru", "ture", "1a", "yesno", "2", "-1", "开启"} {
		t.Setenv("FF_LTC_FLAG_TEST", v)
		if envFlagEnabled("FF_LTC_FLAG_TEST") {
			t.Errorf("env=%q 是不可识别值，必须判关", v)
		}
	}

	if envFlagEnabled("FF_LTC_FLAG_TEST_UNSET_XYZ") {
		t.Error("未设置的开关必须判关")
	}
}
