{ pkgs, config, ... }:

{
  # https://devenv.sh/packages/
  packages = with pkgs; [
    gh
    git
    jq
    python3
    trivy # procyde/update-deps.sh
    pinact # procyde/update-actions.sh
  ];

  # https://devenv.sh/languages/
  # go.mod asks for Go 1.26; an older Go from nixpkgs fetches it on demand
  # (GOTOOLCHAIN=auto).
  languages.go.enable = true;
  languages.go.lsp.enable = true;
  languages.javascript.enable = true;
  languages.javascript.nodejs.enable = true;
  languages.javascript.npm.enable = true;

  # Shortcuts for the fork workflow, see procyde/README.md.
  scripts.workspace.exec = ''${config.devenv.root}/procyde/workspace.sh "''${1:-$(dirname ${config.devenv.root})}"'';
  scripts.sync-upstream.exec = ''${config.devenv.root}/procyde/sync-upstream.sh "$@"'';
  scripts.check-stacks.exec = ''
    . ${config.devenv.root}/procyde/lib.sh
    for s in "''${STACKS[@]}"; do
      IFS='|' read -r dir base _ _ <<<"$s"
      echo "== $dir"; ${config.devenv.root}/procyde/check-stack.sh "$WS/$dir" "upstream/$base"
    done
  '';

  enterShell = ''
    if [ ! -f "$(dirname "$DEVENV_ROOT")/go.work" ]; then
      echo "Run 'workspace' once to clone shuffle-shared and shuffle-orborus next to this repository."
    fi
  '';

  # https://devenv.sh/integrations/treefmt/
  # Only our own files: reformatting upstream code would turn every upstream
  # update into conflicts. This repository has no fork-owned Go code.
  treefmt = {
    enable = true;
    config.programs.nixpkgs-fmt.enable = true;
  };

  # https://devenv.sh/git-hooks/
  git-hooks.hooks.treefmt.enable = true;

  dotenv.disableHint = true;
}
