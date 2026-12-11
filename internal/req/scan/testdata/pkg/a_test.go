package pkg

import (
	"testing"

	"github.com/praetorianer777/netmap/internal/req"
)

func TestOne(t *testing.T) {
	req.Verifies(t, "DEMO-R1")
}

func TestTwo(t *testing.T) {
	req.Verifies(t, "DEMO-R2")
	t.Log("checked the first part")
	req.Verifies(t, "DEMO-R3", "DEMO-R4")
}

func TestNoKey(t *testing.T) {
	req.Verifies(t, "not a key")
	t.Log("DEMO-R9 is mentioned, not verified")
	// req.Verifies(t, "DEMO-R8")
}
