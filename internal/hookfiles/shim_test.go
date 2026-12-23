package hookfiles

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

// shimSum is the sha256 of the pre-push shim of the hatch that tools/hatch.mod pins (v0.27.0), which
// `hatch hook shim` prints: hooks/pre-push is those bytes and no others. The shim runs the pinned hatch
// itself, so what a push checks changes by moving the pin. Moving the pin to a hatch whose shim differs
// moves this sum and hooks/pre-push in the same commit.
const shimSum = "f1663c4c0b7bbb8d00ace7fe6a45a9b8fbbdcf0aaefe8bddc07e1079e81f40cd"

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
