package domain

import (
	"testing"
	"time"
)

func TestParseClock(t *testing.T) {
	testCases := []struct {
		input   string
		want    time.Duration
		wantErr bool
	}{
		{"17:40", 17*time.Hour + 40*time.Minute, false},
		{"17:45:17", 17*time.Hour + 45*time.Minute + 17*time.Second, false},
		{"00:00", 0, false},
		{"24:10", 24*time.Hour + 10*time.Minute, false},
		{"17", 0, true},
		{"17:60", 0, true},
		{"aa:10", 0, true},
		{"-1:10", 0, true},
		{"", 0, true},
	}
	for _, testCase := range testCases {
		t.Run(testCase.input, func(t *testing.T) {
			got, err := ParseClock(testCase.input)
			if (err != nil) != testCase.wantErr || got != testCase.want {
				t.Errorf("ParseClock(%q) = %v, %v; esperado %v, erro %v",
					testCase.input, got, err, testCase.want, testCase.wantErr)
			}
		})
	}
}

func TestPositionAt(t *testing.T) {
	location, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		t.Fatal(err)
	}

	testCases := []struct {
		name      string
		fetchedAt string
		gpsClock  string
		want      string
	}{
		{"mesmo dia", "2026-12-07 17:45:30", "17:45:17", "2026-12-07 17:45:17"},
		{"GPS antes da meia-noite, busca depois", "2026-12-08 00:00:05", "23:59:50", "2026-12-07 23:59:50"},
		{"relógio do GPS adiantado na virada", "2026-12-07 23:59:58", "00:00:01", "2026-12-08 00:00:01"},
		{"GPS atrasado algumas horas", "2026-12-07 10:00:00", "06:00:00", "2026-12-07 06:00:00"},
	}
	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			fetchedAt := mustParseLocalTime(t, testCase.fetchedAt, location)
			want := mustParseLocalTime(t, testCase.want, location)

			got := PositionAt(fetchedAt, mustParseClock(t, testCase.gpsClock), location)
			if !got.Equal(want) {
				t.Errorf("PositionAt(%s, %s) = %v, esperado %v", testCase.fetchedAt, testCase.gpsClock, got, want)
			}
		})
	}
}

func TestParseValidFrom(t *testing.T) {
	want := time.Date(2026, 11, 23, 0, 0, 0, 0, time.UTC)
	if got := ParseValidFrom("Dias Úteis - Convencional (23-11-2026)"); got == nil || !got.Equal(want) {
		t.Errorf("ParseValidFrom() = %v, esperado %v", got, want)
	}

	for _, description := range []string{"Sábados - Convencional", "Inválida (31-02-2026)", ""} {
		if got := ParseValidFrom(description); got != nil {
			t.Errorf("ParseValidFrom(%q) = %v, esperado nil", description, got)
		}
	}
}

func TestServiceFamily(t *testing.T) {
	testCases := []struct{ input, want string }{
		{"Dias Úteis - Convencional (23-11-2026)", "Dias Úteis - Convencional"},
		{"Sábados - Convencional", "Sábados - Convencional"},
	}
	for _, testCase := range testCases {
		if got := ServiceFamily(testCase.input); got != testCase.want {
			t.Errorf("ServiceFamily(%q) = %q, esperado %q", testCase.input, got, testCase.want)
		}
	}
}

func mustParseLocalTime(t *testing.T, value string, location *time.Location) time.Time {
	t.Helper()
	parsed, err := time.ParseInLocation("2006-01-02 15:04:05", value, location)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}

func mustParseClock(t *testing.T, value string) time.Duration {
	t.Helper()
	parsed, err := ParseClock(value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed
}
