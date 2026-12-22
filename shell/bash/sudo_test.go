package bash_test

import "testing"

// What it costs when this fails: sudo's run is read as the command.
func TestCommandsTakesOffSudosRun(t *testing.T) {
	t.Parallel()
	reads(t, "sudo run git push", push, "W:sudo|run")
	reads(t, "sudo.exe -E run -D x git push", push, "W:sudo.exe|-E|run|-D|x")
	reads(t, "sudo run -- git push", push, "W:sudo|run|--")
	reads(t, "sudo -- run git push", "run|git|push", "W:sudo|--")
	reads(t, "sudo run run git push", "run|git|push", "W:sudo|run")
	reads(t, "sudo run", "sudo|run")
	reads(t, "sudo $x git push", "$x|git|push", "W:sudo")
	reads(t, "doas run git push", "run|git|push", "W:doas")
}
