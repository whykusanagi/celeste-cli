package shellrun

import "strings"

// pipelineScript lets the interpreter evaluate pipelines, including
// conditionals and explicit error recovery. Never try to infer a failure
// from stderr or repeat a command to find out which stage failed.
func (s Selection) pipelineScript(script string) string {
	if !strings.Contains(script, "|") {
		return script
	}
	var statuses string
	switch s.Dialect {
	case "bash":
		statuses = "${PIPESTATUS[@]}"
	case "zsh":
		statuses = "${pipestatus[@]}"
	default:
		return script
	}

	// A short reader such as head commonly closes a producer's pipe
	// early (141 = SIGPIPE). Only forgive an upstream 141 when the
	// consumer succeeded. Preserve all other failures, including an
	// earlier failing stage masked by SIGPIPE. Do not claim success
	// when pipefail might have skipped the right side of an AND list.
	const enable = "set -o pipefail; "
	if strings.LastIndex(script, "&&") > strings.LastIndexByte(script, '|') {
		return enable + script
	}
	// Install the handler before the script so it cannot become part of
	// a heredoc or continuation. Capture $? and the array together.
	return enable + `trap 'set -- "$?" "` + statuses + `"
if [ "$1" = 141 ] && [ "$#" -gt 2 ]; then
    shift
    _celeste_failure=0
    _celeste_pipe=0
    for _celeste_stage do
        case "$_celeste_stage" in
            0) ;;
            141) _celeste_pipe=1 ;;
            *) _celeste_failure=$_celeste_stage ;;
        esac
    done
    if [ "$_celeste_pipe" = 1 ] && [ "$_celeste_stage" = 0 ]; then exit "$_celeste_failure"; fi
fi' EXIT; ` + script
}
