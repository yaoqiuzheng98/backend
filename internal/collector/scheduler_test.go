package collector

import (
	"errors"
	"testing"
)

func TestValidateCron(t *testing.T) {
	if err := ValidateCron(""); err != nil {
		t.Fatalf("empty cron: %v", err)
	}
	if err := ValidateCron("0 9 * * *"); err != nil {
		t.Fatalf("valid cron: %v", err)
	}
	if err := ValidateCron("bad cron"); !errors.Is(err, ErrInvalidCron) {
		t.Fatalf("invalid cron err = %v, want ErrInvalidCron", err)
	}
}
