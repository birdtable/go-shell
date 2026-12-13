package hookfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// shimSum is the sha256 of the pre-push shim of the hatch that tools/hatch.mod pins (v0.19.3), which
// `hatch hook shim` prints: hooks/pre-push is those bytes and no others. The shim runs the pinned hatch
// itself, so what a push checks changes by moving the pin. Moving the pin to a hatch whose shim differs
// moves this sum and hooks/pre-push in the same commit.
const shimSum = "a8ce21b0bc10b03e761dc07300efbdcf3705c892cf6a90e576c08858178dd4ea"

// TestPrePushIsHatchsShimByteForByte holds hooks/pre-push to the shim of the pinned hatch. A line of
// its own would let the pushed branch choose its own check.
func TestPrePushIsHatchsShimByteForByte(t *testing.T) {
	t.Parallel()
	body, err := os.ReadFile(filepath.Join(root, "hooks", hook))
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	if got := hex.EncodeToString(sum[:]); got != shimSum {
		t.Errorf("hooks/%s has sha256 %s; want hatch's shim, %s", hook, got, shimSum)
	}
}
