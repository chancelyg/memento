package auth

import (
	"testing"
)

func TestTOTPVector(t *testing.T) {
	// RFC 6238 SHA-1 test key and time steps, truncated to six digits.
	for sec, want := range map[int64]string{59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130"} {
		if got := OTP("GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ", sec/30); got != want {
			t.Errorf("step %d mismatch", sec/30)
		}
	}
}
