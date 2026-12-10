# Task ci-gragas's shell, kept out of Taskfile.yml, whose lint refuses it: the old gragas check step, verbatim.
set -eo pipefail
mkdir -p "$HOME/.config/gragas"
printf 'version: 1\nprograms:\n  git: %s\n' "$(command -v git)" > "$HOME/.config/gragas/settings.yaml"
go tool -modfile=tools/gragas.mod gragas fetch --apply
go tool -modfile=tools/gragas.mod gragas check --plain
