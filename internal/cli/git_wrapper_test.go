package cli

// gitSubcommandShell sets $subcommand in a fake git script to the Git
// subcommand of its arguments, after the global options the CLI passes.
const gitSubcommandShell = `subcommand=
skip=
for arg do
	if [ -n "$skip" ]; then skip=; continue; fi
	case "$arg" in
	-c|-C|--git-dir|--work-tree|--namespace|--config-env|--exec-path) skip=1 ;;
	-*) ;;
	*) subcommand=$arg; break ;;
	esac
done
`
