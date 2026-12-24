package buildinfo

import "testing"

func TestParseMetricEscapedLabels(t *testing.T) {
	const text = `# TYPE rf4_build_info gauge
rf4_build_info{source="work\\new\\a,b=1\\\"demo\"\nend",commit="abc1234",process="gameserver",version="v2,rc=1",extra="a,commit=\"other\"",buildts="20260101010000"} 1
`
	version, buildts, commit, source, ok := ParseMetric(text)
	if !ok || version != "v2,rc=1" || buildts != "20260101010000" || commit != "abc1234" || source != "work\\new\\a,b=1\\\"demo\"\nend" {
		t.Fatalf("ParseMetric = (%q, %q, %q, %q, %t)", version, buildts, commit, source, ok)
	}
}

func TestParseMetricIdentity(t *testing.T) {
	for _, text := range []string{
		`other_metric{version="dev"} 1`,
		`rf4_build_info{process="gameserver"} 1`,
		`rf4_build_info{process="gameserver",version=""} 1`,
	} {
		if _, _, _, _, ok := ParseMetric(text); ok {
			t.Errorf("ParseMetric(%q) returned ok without a version", text)
		}
	}

	const dev = `rf4_build_info{process="gateway",version="dev",buildts="0",commit="unknown",source="unknown"} 1`
	version, buildts, commit, source, ok := ParseMetric(dev)
	if !ok || version != "dev" || buildts != "0" || commit != "unknown" || source != "unknown" {
		t.Fatalf("ParseMetric = (%q, %q, %q, %q, %t)", version, buildts, commit, source, ok)
	}
}
