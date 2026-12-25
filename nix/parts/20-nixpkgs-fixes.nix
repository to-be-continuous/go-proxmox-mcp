{ inputs, ... }: {
  perSystem = { system, ... }: {
    _module.args.pkgs = import inputs.nixpkgs {
      inherit system;
      overlays = [
        (_final: prev: {
          # Work around nixpkgs-unstable tomli 2.5.0 vs semgrep tomli~=2.4.0 constraint.
          semgrep = prev.semgrep.overridePythonAttrs (old: {
            pythonRelaxDeps = (old.pythonRelaxDeps or [ ]) ++ [ "tomli" ];
          });
        })
      ];
    };
  };
}
