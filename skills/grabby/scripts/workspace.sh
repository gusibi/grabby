#!/usr/bin/env bash
# Grabby creator workspace CLI helper.
# Wraps /api/workspaces/* so any AI agent can inspect today's picks, manage
# reusable post templates, generate/rewrite drafts, and write drafts back.
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
# shellcheck source=_lib.sh
source "$DIR/_lib.sh"

usage() {
  cat <<'EOF'
Usage: workspace.sh <command> [args...]

Commands:
  list                                            List all workspaces
  picks <ws_id>                                   Refresh (view) and return ranked board & daily picks
  materials <ws_id>                               List current candidate items in workspace
  drafts <ws_id>                                  List saved drafts and AI results
  templates <ws_id>                               List custom + builtin post templates
  extract-template <ws_id> <item_id> [platform] [format]
                                                  Decompose a post into a reusable template skeleton
  delete-template <ws_id> <tpl_id>                Delete a custom template
  generate <ws_id> <item_id> [platform] [format] [tone] [template_id] [notes]
                                                  Generate a draft (platform: X|小红书|公众号, format: post|article|script|outline, tone: crisp|friendly|sharp)
  rewrite <ws_id> <draft_id> <revision> <instruction> [card_index]
                                                  Rewrite full draft or a single card (0-based card_index)
  create-draft <ws_id> <title> <body> [platform] [format]
                                                  Save an agent-written draft back into Grabby
  note <ws_id> <item_id> <body>                   Save first-hand author notes for a topic item
  cluster <ws_id>                                 Trigger AI cross-lingual topic clustering (up to 60 uncached items)
EOF
}

cmd="${1:-}"
shift || true

case "$cmd" in
  ""|-h|--help|help)
    usage
    ;;
  list)
    gb_get "/api/workspaces"
    ;;
  picks)
    ws="${1:-}"; [[ -n "$ws" ]] || die "missing ws_id"
    gb_post "/api/workspaces/${ws}/run?view=1" '{}'
    ;;
  materials)
    ws="${1:-}"; [[ -n "$ws" ]] || die "missing ws_id"
    gb_get "/api/workspaces/${ws}/materials"
    ;;
  drafts)
    ws="${1:-}"; [[ -n "$ws" ]] || die "missing ws_id"
    gb_get "/api/workspaces/${ws}/results"
    ;;
  templates)
    ws="${1:-}"; [[ -n "$ws" ]] || die "missing ws_id"
    gb_get "/api/workspaces/${ws}/templates"
    ;;
  extract-template)
    ws="${1:-}"; item_id="${2:-}"
    [[ -n "$ws" && -n "$item_id" ]] || die "usage: extract-template <ws_id> <item_id> [platform] [format]"
    platform="${3:-}"; fmt="${4:-}"
    body="{\"item_id\":${item_id},\"platform\":$(json_string "$platform"),\"format\":$(json_string "$fmt")}"
    gb_post "/api/workspaces/${ws}/templates/extract" "$body"
    ;;
  delete-template)
    ws="${1:-}"; tpl_id="${2:-}"
    [[ -n "$ws" && -n "$tpl_id" ]] || die "usage: delete-template <ws_id> <tpl_id>"
    curl -sS -X DELETE "$BASE/api/workspaces/${ws}/templates/${tpl_id}" ${AUTH_ARGS[@]+"${AUTH_ARGS[@]}"}
    ;;
  generate)
    ws="${1:-}"; item_id="${2:-}"
    [[ -n "$ws" && -n "$item_id" ]] || die "usage: generate <ws_id> <item_id> [platform] [format] [tone] [template_id] [notes]"
    platform="${3:-X}"; fmt="${4:-post}"; tone="${5:-}"; tpl="${6:-}"; notes="${7:-}"
    body="{\"WorkspaceID\":${ws},\"ItemIDs\":[${item_id}],\"Platform\":$(json_string "$platform"),\"Format\":$(json_string "$fmt"),\"Tone\":$(json_string "$tone"),\"TemplateID\":$(json_string "$tpl"),\"Notes\":$(json_string "$notes")}"
    gb_post "/api/workspaces/generate" "$body"
    ;;
  rewrite)
    ws="${1:-}"; draft_id="${2:-}"; rev="${3:-}"; instr="${4:-}"
    [[ -n "$ws" && -n "$draft_id" && -n "$rev" && -n "$instr" ]] || die "usage: rewrite <ws_id> <draft_id> <revision> <instruction> [card_index]"
    card_idx="${5:-}"
    extra=""
    if [[ -n "$card_idx" ]]; then
      extra=",\"CardIndex\":${card_idx}"
    fi
    body="{\"ID\":${draft_id},\"Revision\":${rev},\"Instruction\":$(json_string "$instr")${extra}}"
    gb_post "/api/workspaces/${ws}/rewrite" "$body"
    ;;
  create-draft)
    ws="${1:-}"; title="${2:-}"; text="${3:-}"
    [[ -n "$ws" && -n "$title" ]] || die "usage: create-draft <ws_id> <title> <body> [platform] [format]"
    platform="${4:-X}"; fmt="${5:-post}"
    body="{\"title\":$(json_string "$title"),\"draft\":$(json_string "$text"),\"platform\":$(json_string "$platform"),\"format\":$(json_string "$fmt")}"
    gb_post "/api/workspaces/${ws}/drafts" "$body"
    ;;
  note)
    ws="${1:-}"; item_id="${2:-}"; text="${3:-}"
    [[ -n "$ws" && -n "$item_id" ]] || die "usage: note <ws_id> <item_id> <body>"
    body="{\"item\":${item_id},\"body\":$(json_string "$text")}"
    gb_post "/api/workspaces/${ws}/notes" "$body"
    ;;
  cluster)
    ws="${1:-}"; [[ -n "$ws" ]] || die "missing ws_id"
    gb_post "/api/workspaces/${ws}/cluster" '{}'
    ;;
  *)
    die "unknown command: $cmd (run --help)"
    ;;
esac
