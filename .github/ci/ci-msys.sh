# Task ci-msys's shell, kept out of Taskfile.yml, whose lint refuses it.
set -eo pipefail
for bash in "$PROGRAMFILES/Git/bin/bash.exe" "$SYSTEMDRIVE/msys64/usr/bin/bash.exe"; do
  if [ ! -f "$bash" ]; then echo "no bash at $bash"; exit 1; fi
done
go test ./shell -run '^(TestQuoteMSYSLineGivesAProgramTheArgvInGitBash|TestMSYSProbe)$' -count=1 -v
