package count

import "testing"

func TestCompile(t *testing.T) {
	cases := []struct {
		kw, text string
		want     bool
	}{
		{"RNAi", "we used rnai lines", true},
		{"RNAi", "shRNAis", false},
		{"loss of function", "loss-of-function alleles", true},
		{"screen*", "screening revealed", true},
		{"screen*", "touchscreen", false},
		{"genetic screen", "a genetic  screen", true},
		{"re:CRISPR|Cas9", "Cas9 editing", true},
		{"re:\\bgenetic\\w*[\\s-]+(?:[\\w-]+[\\s-]+){0,3}screen\\w*", "genetic dominant modifier screen", true},
		{"re:\\bmutant[\\s-]+screens?\\b", "Dys mutant screening of larvae", false},
		{"3'UTR", "the 3'UTR region", true},
	}
	for _, c := range cases {
		re, err := compileKeyword(c.kw)
		if err != nil {
			t.Fatalf("%q: %v", c.kw, err)
		}
		if got := re.MatchString(c.text); got != c.want {
			t.Errorf("%q on %q = %v, want %v (regexp %s)", c.kw, c.text, got, c.want, re)
		}
	}
}

func TestCompileRejectsLookaround(t *testing.T) {
	if _, err := compileKeyword("re:(?<!x)y"); err == nil {
		t.Error("expected RE2 to reject lookbehind")
	}
}
