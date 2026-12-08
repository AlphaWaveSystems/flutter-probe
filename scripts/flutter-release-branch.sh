#!/usr/bin/env bash
# Release-branch automation for stable Flutter releases (docs/compat/README.md, rule 6). The workflows
# .github/workflows/flutter-release-branch.yml, flutter-release-test.yml and compat-drift.yml call this script; the Go tests in
# flutter_release_branch_test.go run it against fixtures. It never pushes and never calls GitHub.
#
#   flutter-release-branch.sh version       MANIFEST
#   flutter-release-branch.sh decide        MANIFEST LOG BRANCHES PULLS REPO OWN
#   flutter-release-branch.sh own-branch    COMMITS FILES
#   flutter-release-branch.sh same-head     DECIDED FETCHED
#   flutter-release-branch.sh verify-resume MANIFEST VERSION FRESH_CATALOG BRANCH_CATALOG BASE_LOG BRANCH_LOG
#   flutter-release-branch.sh verify-sums   DIR
#   flutter-release-branch.sh own-pulls     PULLS REPO BRANCH
#   flutter-release-branch.sh drift-state   PULLS REPO BRANCH NOW_EPOCH MAX_DAYS
#   flutter-release-branch.sh has-entry     LOG VERSION
#   flutter-release-branch.sh stub          MANIFEST VERSION LOG
#   flutter-release-branch.sh check-entry   LOG VERSION
#   flutter-release-branch.sh pr-body       VERSION OLD_CATALOG NEW_CATALOG
#   flutter-release-branch.sh analysis-summary    FILE VERSION
#   flutter-release-branch.sh analysis-annotation FILE VERSION
#
# MANIFEST is Flutter's release manifest (releases_linux.json). LOG is docs/compat/RELEASES.md. BRANCHES is a file of
# `git ls-remote` lines of this repository. PULLS is the JSON array of GET repos/<repo>/pulls. Only pull requests whose head
# is a branch of REPO count: a pull request from a fork that uses the same branch name is ignored everywhere. OWN is the
# output of own-branch for release/flutter-<version>: a branch is resumed only when it is this workflow's own work.
# COMMITS is one line per commit of origin/main..branch: sha, author name, author address, and yes or no (its parent is in
# main's history). FILES is the names the branch changes against main (origin/main...branch).
set -euo pipefail

VERSION_RE='^[0-9]+\.[0-9]+\.[0-9]+$'
HASH_RE='^[0-9a-f]{40}$'
DATE_RE='^[0-9]{4}-[0-9]{2}-[0-9]{2}$'

die() {
	echo "flutter-release-branch: $*" >&2
	exit 1
}

# stable_line MANIFEST prints "version dart hash date" of the stable release the manifest's current_release.stable names (the
# first entry of that hash on the stable channel: one entry per architecture), or nothing when there is none.
stable_line() {
	jq -r '
		(.current_release.stable // "") as $h
		| ([.releases[] | select(.channel == "stable" and .hash == $h)][0]
			| if . == null then empty
			  else "\(.version) \(.dart_sdk_version) \(.hash) \((.release_date // "") | .[0:10])" end)
	' "$1"
}

# logged LOG VERSION succeeds when a "## Flutter <version>" heading of LOG names VERSION exactly.
logged() {
	awk -v v="$2" '/^## Flutter / { if ($3 == v) found = 1 } END { exit !found }' "$1"
}

# release_versions BRANCHES prints the version of every release/flutter-<x.y.z> line, one per line. Other names do not count.
release_versions() {
	sed -En 's#.*release/flutter-([0-9]+\.[0-9]+\.[0-9]+)$#\1#p' "$1"
}

# own_pulls PULLS REPO BRANCH prints "number state created_at" for each pull request whose head is BRANCH of REPO itself.
own_pulls() {
	jq -r --arg repo "$2" --arg branch "$3" '
		.[] | select(.head.repo.full_name == $repo and .head.ref == $branch)
		| "\(.number) \(.state) \(.created_at)"
	' "$1"
}

# valid_fields VERSION DART HASH DATE fails with the first field that is not what a stable release looks like.
valid_fields() {
	[[ $1 =~ $VERSION_RE ]] || { echo "version $1 is not x.y.z"; return 1; }
	[[ $2 =~ $VERSION_RE ]] || { echo "Dart version $2 is not x.y.z"; return 1; }
	[[ $3 =~ $HASH_RE ]] || { echo "framework hash is not 40 lower-case hex digits"; return 1; }
	[[ $4 =~ $DATE_RE ]] || { echo "release date $4 is not YYYY-MM-DD"; return 1; }
}

cmd_version() {
	local line version dart hash date why
	line=$(stable_line "$1")
	if [ -z "$line" ]; then
		echo "version=none"
		return 0
	fi
	read -r version dart hash date <<<"$line"
	if ! why=$(valid_fields "$version" "$dart" "$hash" "$date"); then
		die "the manifest's stable release is not usable: $why"
	fi
	echo "version=$version"
}

# The bot the release-branch workflow commits as (publish, docs/compat/README.md). A branch is resumed only when its one commit is
# this bot's, on top of main's history, and changes exactly the two generated files.
BOT_NAME="github-actions[bot]"
BOT_EMAIL="41898282+github-actions[bot]@users.noreply.github.com"

# cmd_own_branch COMMITS FILES prints "own=yes reason=run-work" when the branch is this workflow's own work, and "own=no reason=..."
# with the first condition it fails otherwise. The conditions, in order: no commit on top of main; more than one commit; the commit
# is not the bot's (name and address); its parent is not in main's history; the files changed are not exactly the two generated files.
cmd_own_branch() {
	local commits=$1 files=$2 n sha name email onmain
	[ -r "$commits" ] && [ -r "$files" ] || die "own-branch needs the commits and the files of the branch"
	n=$(grep -c . "$commits" || true)
	if [ "$n" -eq 0 ]; then
		echo "own=no reason=no-commits"
		return 0
	fi
	if [ "$n" -gt 1 ]; then
		echo "own=no reason=extra-commit"
		return 0
	fi
	IFS=$'\t' read -r sha name email onmain <"$commits"
	if [ "$name" != "$BOT_NAME" ] || [ "$email" != "$BOT_EMAIL" ]; then
		echo "own=no reason=not-bot-author"
		return 0
	fi
	if [ "$onmain" != "yes" ]; then
		echo "own=no reason=not-on-main"
		return 0
	fi
	if [ "$(grep -c . "$files" || true)" -ne 2 ] || ! grep -Fxq "docs/compat/catalog.json" "$files" || ! grep -Fxq "docs/compat/RELEASES.md" "$files"; then
		echo "own=no reason=changed-other-files"
		return 0
	fi
	echo "own=yes reason=run-work head=$sha"
}

cmd_decide() {
	local manifest=$1 log=$2 branches=$3 pulls=$4 repo=$5 ownfile=$6
	local line version dart hash date why versions own older="" v
	line=$(stable_line "$manifest")
	if [ -z "$line" ]; then
		echo "action=none"
		echo "reason=no-stable-release"
		return 0
	fi
	read -r version dart hash date <<<"$line"
	if ! why=$(valid_fields "$version" "$dart" "$hash" "$date"); then
		echo "action=error"
		echo "reason=malformed-release"
		echo "flutter-release-branch: the manifest's stable release is not usable: $why" >&2
		return 1
	fi
	echo "version=$version"
	echo "dart=$dart"
	echo "hash=$hash"
	echo "date=$date"
	if logged "$log" "$version"; then
		echo "action=none"
		echo "reason=logged"
		return 0
	fi
	# Pull requests of this repository for the version, in any state. A fork's pull request does not count.
	own=$(own_pulls "$pulls" "$repo" "release/flutter-$version")
	if grep -q ' open ' <<<"$own"; then
		echo "action=none"
		echo "reason=pr-open"
		return 0
	fi
	if [ -n "$own" ]; then
		echo "action=none"
		echo "reason=pr-closed"
		return 0
	fi
	versions=$(release_versions "$branches")
	if grep -Fxq "$version" <<<"$versions"; then
		# The branch exists and no pull request of this repository was opened for it. It is resumed only when it is this workflow's own
		# work (an earlier run stopped half-way), and the head that own-branch checked goes to the job outputs. Anything else is a branch a
		# person made: nothing is written, and a person decides.
		[ -r "$ownfile" ] || die "decide needs the output of own-branch"
		if [ "$(awk '{ print $1 }' "$ownfile")" = "own=yes" ]; then
			echo "action=resume"
			echo "reason=branch-without-pr"
			echo "head=$(awk '{ print $3 }' "$ownfile" | sed 's/^head=//')"
			return 0
		fi
		echo "action=none"
		echo "reason=branch-not-ours"
		echo "ownreason=$(awk '{ print $2 }' "$ownfile" | sed 's/^reason=//')"
		return 0
	fi
	# Release branches of older versions that exist: a patch release says so on their pull requests.
	while IFS= read -r v; do
		[ -n "$v" ] || continue
		if [ "$v" != "$version" ] && [ "$(printf '%s\n%s\n' "$v" "$version" | sort -V | head -n1)" = "$v" ]; then
			older="${older:+$older }$v"
		fi
	done <<<"$(sort -uV <<<"$versions")"
	echo "action=create"
	echo "reason=new-stable"
	echo "older=$older"
}

cmd_drift_state() {
	local pulls=$1 repo=$2 branch=$3 now=$4 max=$5 open days
	open=$(own_pulls "$pulls" "$repo" "$branch" | awk '$2 == "open" { print $3 }' | head -n1)
	if [ -z "$open" ]; then
		echo "state=none"
		echo "days=0"
		return 0
	fi
	days=$(jq -rn --argjson now "$now" --arg t "$open" '(($now - ($t | fromdateiso8601)) / 86400) | floor')
	if [ "$days" -gt "$max" ]; then
		echo "state=stale"
	else
		echo "state=fresh"
	fi
	echo "days=$days"
}

# cmd_has_entry is the existence check: the entry of VERSION is in LOG, TODO items or not.
cmd_has_entry() {
	logged "$1" "$2" || die "$1 has no entry for $2"
}

# stub_entry VERSION DART HASH DATE prints the stub entry of a stable release. Its TODO items are what check-entry refuses.
stub_entry() {
	local version=$1 dart=$2 hash=$3 date=$4
	cat <<EOF
## Flutter $version (stable) with Dart $dart

- **Released:** $date (the release manifest, releases_linux.json, read by the release-branch workflow).
- **Framework revision:** $hash.
- **Dart:** $dart (the manifest).
- **Release notes:** https://docs.flutter.dev/release/release-notes/release-notes-$version
- **Breaking changes:** https://docs.flutter.dev/release/breaking-changes
- **Catalog:** regenerated by the release-branch workflow from this SDK. Its added, removed and deprecated widgets are in the pull request body and must be reviewed.
- **What changed:** TODO: the release notes and breaking-change list, read for FlutterProbe (what affects it, what was done or must be done).
- **Dart changes:** TODO.
- **Tool requirements:** TODO: the Gradle, AGP, Kotlin and Xcode minimums the fixtures use, read from the tool source.
- **Analyzer:** TODO: the probe_agent analysis infos on this SDK, as the test workflow reports them, and what they mean.
- **Fixture suite:** TODO: run on a named simulator and emulator, and the matrix rows it sets.
- **Assessed:** no. TODO until every TODO above is replaced.

EOF
}

cmd_stub() {
	local manifest=$1 version=$2 log=$3
	local line dart hash date why manifest_version tmp n
	line=$(stable_line "$manifest")
	[ -n "$line" ] || die "the manifest names no stable release"
	read -r manifest_version dart hash date <<<"$line"
	[ "$manifest_version" = "$version" ] || die "the manifest's stable release is $manifest_version, not $version"
	if ! why=$(valid_fields "$version" "$dart" "$hash" "$date"); then
		die "not written: $why"
	fi
	if logged "$log" "$version"; then
		die "RELEASES.md already has an entry for $version"
	fi
	tmp=$(mktemp "${TMPDIR:-/tmp}/release-log.XXXXXX")
	n=$(grep -n '^## Flutter ' "$log" | head -n1 | cut -d: -f1 || true)
	if [ -n "$n" ]; then
		head -n "$((n - 1))" "$log" >"$tmp"
		stub_entry "$version" "$dart" "$hash" "$date" >>"$tmp"
		tail -n "+$n" "$log" >>"$tmp"
	else
		cat "$log" >"$tmp"
		printf '\n' >>"$tmp"
		stub_entry "$version" "$dart" "$hash" "$date" >>"$tmp"
	fi
	mv "$tmp" "$log"
}

# cmd_check_entry fails while the entry of VERSION in LOG has a TODO, and when LOG has no entry for it.
cmd_check_entry() {
	local log=$1 version=$2
	logged "$log" "$version" || die "$log has no entry for $version"
	local todo
	todo=$(awk -v v="$version" '
		/^## Flutter / { inside = ($3 == v) }
		inside && /TODO/ { print NR }
	' "$log")
	if [ -n "$todo" ]; then
		echo "$log: the entry for $version still has TODO items (lines: $(echo "$todo" | tr '\n' ' ' | sed 's/ $//'))"
		return 1
	fi
	echo "$log: the entry for $version has no TODO items"
}

# catalog_diff OLD NEW prints the widgets added, removed and changed (base, abstract or deprecated), and the counts.
# Names only: a rename shows as one removed and one added widget, which the reviewer reads as a possible rename.
catalog_diff() {
	jq -rn --slurpfile o "$1" --slurpfile n "$2" '
		def byKey: map({key: "\(.name) (\(.library))", value: .}) | from_entries;
		($o[0].widgets | byKey) as $om
		| ($n[0].widgets | byKey) as $nm
		| ([$nm | keys[] | select($om[.] == null)]) as $added
		| ([$om | keys[] | select($nm[.] == null)]) as $removed
		| ([$nm | keys[] | select($om[.] != null)]) as $common
		| ([$common[] | select(($om[.].base != $nm[.].base) or (($om[.].abstract // false) != ($nm[.].abstract // false)) or (($om[.].deprecated // false) != ($nm[.].deprecated // false)))]) as $changed
		| "Widgets: \($o[0].widgets | length) in the old catalog (Flutter \($o[0].flutter.version)), \($n[0].widgets | length) in the new (Flutter \($n[0].flutter.version))."
		, "Added (\($added | length)): \(if ($added | length) == 0 then "none" else ($added | join(", ")) end)"
		, "Removed (\($removed | length)): \(if ($removed | length) == 0 then "none" else ($removed | join(", ")) end)"
		, "Base, abstract or deprecated changed (\($changed | length)): \(if ($changed | length) == 0 then "none" else ($changed | join(", ")) end)"
	'
}

cmd_pr_body() {
	local version=$1 old=$2 new=$3 diff_text
	diff_text=$(catalog_diff "$old" "$new")
	cat <<EOF
Flutter $version is the newest stable release (the release manifest names it). This pull request was opened by
\`.github/workflows/flutter-release-branch.yml\` (docs/compat/README.md, rule 6). It makes \`docs/compat/catalog.json\` from that SDK and adds the
entry of $version to \`docs/compat/RELEASES.md\` with its TODO items. The release-branch test workflow
(\`flutter-release-test.yml\`) fails while a TODO item remains, so the entry must be finished before this can merge.

## Checklist (the standing rule for every stable release)

- [ ] The release notes and the breaking-change list were read, and what affects FlutterProbe is in the RELEASES.md entry.
- [ ] The catalog diff below was reviewed; the matrix rows (\`docs/compat/MATRIX.md\`) of the families it touches are updated, or say "not assessed".
- [ ] The Dart changes of the release are in the RELEASES.md entry.
- [ ] The tool requirements (Gradle, AGP, Kotlin, Xcode) the fixtures use are read and recorded. No workflow checks them: this item is the check.
- [ ] The Dart SDK version is recorded in the entry. No workflow checks it beyond the manifest.
- [ ] The fixture suite was run on this release on a named simulator and a named emulator. Hosted runners cannot do this; it is a manual step.
- [ ] The analyzer infos of probe_agent on this SDK are recorded in the entry. The test workflow reports them and does not block on them.
- [ ] Every TODO item in the RELEASES.md entry is replaced.

## Catalog diff

$diff_text

A rename is not detected from names: a widget that is removed and a widget that is added in one family may be one rename. Check the family's
screen (\`native-test-apps/flutter/lib/widget_families.dart\`) for each.

## Merging

Squash merge to \`main\`, then the branch is deleted. Only the owner merges.
EOF
}

# The analyzer report reads the output that \`dart analyze lib/\` wrote to FILE. A missing FILE means the analysis did not run.
analysis_counts() {
	local file=$1
	ANALYSIS_ERRORS=$(grep -cE '^[[:space:]]*error[[:space:]]+[•-]' "$file" || true)
	ANALYSIS_WARNINGS=$(grep -cE '^[[:space:]]*warning[[:space:]]+[•-]' "$file" || true)
	ANALYSIS_INFOS=$(grep -cE '^[[:space:]]*info[[:space:]]+[•-]' "$file" || true)
}

# analysis_has_result FILE succeeds when the output has a result line: "No issues found!" or "N issue(s) found".
analysis_has_result() {
	grep -qE '^No issues found!|^[0-9]+ issues? found' "$1"
}

cmd_analysis_summary() {
	local file=$1 version=$2
	if [ ! -f "$file" ]; then
		echo "## Analyzer on Flutter $version"
		echo
		echo "The analysis did not run: there is no analyzer output. Read the job log before deciding anything about probe_agent."
		return 0
	fi
	analysis_counts "$file"
	if ! analysis_has_result "$file" && [ "$ANALYSIS_ERRORS" = "0" ] && [ "$ANALYSIS_WARNINGS" = "0" ] && [ "$ANALYSIS_INFOS" = "0" ]; then
		echo "## Analyzer on Flutter $version"
		echo
		echo "The analyzer output has no result line and no analyzer line: the analysis probably crashed. Read the job log; this is not zero issues."
		return 0
	fi
	echo "## Analyzer on Flutter $version"
	echo
	echo "probe_agent (\`dart analyze lib/\`): $ANALYSIS_ERRORS error(s), $ANALYSIS_WARNINGS warning(s), $ANALYSIS_INFOS info(s). Errors fail the job; warnings and infos do not. The release's RELEASES.md entry records what they mean."
}

cmd_analysis_annotation() {
	local file=$1 version=$2
	if [ ! -f "$file" ]; then
		echo "::warning title=Analyzer on Flutter $version::the analysis did not run (no analyzer output)"
		return 0
	fi
	analysis_counts "$file"
	if ! analysis_has_result "$file" && [ "$ANALYSIS_ERRORS" = "0" ] && [ "$ANALYSIS_WARNINGS" = "0" ] && [ "$ANALYSIS_INFOS" = "0" ]; then
		echo "::error title=Analyzer on Flutter $version::the analyzer output has no result line (the analysis probably crashed)"
		return 0
	fi
	if [ "$ANALYSIS_ERRORS" != "0" ]; then
		echo "::error title=Analyzer on Flutter $version::$ANALYSIS_ERRORS error(s) in probe_agent"
	elif [ "$ANALYSIS_WARNINGS" != "0" ] || [ "$ANALYSIS_INFOS" != "0" ]; then
		echo "::warning title=Analyzer on Flutter $version::$ANALYSIS_WARNINGS warning(s) and $ANALYSIS_INFOS info(s) in probe_agent (not blocking)"
	fi
}

# same_head DECIDED FETCHED succeeds when the head that own-branch checked is the head the branch has now. Both are needed: an empty one fails.
cmd_same_head() {
	local decided=$1 fetched=$2
	[ -n "$decided" ] && [ -n "$fetched" ] || die "same-head needs both heads"
	if [ "$decided" != "$fetched" ]; then
		die "the branch is at $fetched, not the $decided that was checked: it moved after the check, so nothing is written; a person decides"
	fi
	echo "same head: $decided"
}

# verify_resume checks that a branch is what the workflow writes for the release: the catalog is byte-identical to a fresh generate of
# that Flutter version, and the RELEASES.md is byte-identical to the stub written on top of the base the branch was made from. Anything
# else stops the run: a person decides. It proves the content matches the generator, not who committed it.
cmd_verify_resume() {
	local manifest=$1 version=$2 fresh=$3 branch_catalog=$4 base=$5 branch_log=$6
	expected=$(mktemp "${TMPDIR:-/tmp}/release-log-expected.XXXXXX")
	trap 'rm -f "${expected:-}"' EXIT
	cp "$base" "$expected"
	cmd_stub "$manifest" "$version" "$expected"
	if ! cmp -s "$fresh" "$branch_catalog"; then
		die "the branch's catalog is not a fresh generate of Flutter $version: main's generator changed after the branch was made, or its output is not reproducible on this runner: a person decides"
	fi
	if ! cmp -s "$expected" "$branch_log"; then
		die "the branch's RELEASES.md is not the stub of Flutter $version on its base: main's stub text changed after the branch was made, or the file was edited: a person decides"
	fi
	echo "verified: the branch's files are what the workflow writes for Flutter $version"
}

# verify_sums DIR checks SHA256SUMS in DIR before a file in it is published: exactly two lines, one for catalog.json and one for
# RELEASES.md, each a plain name (no folder), and then the checksums themselves. It checks the transfer between two jobs, not who made the files.
cmd_verify_sums() {
	local dir=$1 sums line name lines seen_catalog=no seen_log=no
	sums="$dir/SHA256SUMS"
	[ -r "$sums" ] || die "no SHA256SUMS in $dir"
	lines=$(grep -c . "$sums" || true)
	[ "$lines" -eq 2 ] || die "SHA256SUMS lists $lines files: it must list exactly catalog.json and RELEASES.md"
	while IFS= read -r line; do
		if ! [[ $line =~ ^[0-9a-f]{64}\ \ (.+)$ ]]; then
			die "a SHA256SUMS line is not 'sha256  name': refused"
		fi
		name=${BASH_REMATCH[1]}
		case "$name" in
		catalog.json) seen_catalog=yes ;;
		RELEASES.md) seen_log=yes ;;
		*) die "SHA256SUMS names a file that is not one of the two generated files: refused" ;;
		esac
	done <"$sums"
	[ "$seen_catalog" = yes ] && [ "$seen_log" = yes ] || die "SHA256SUMS must name catalog.json and RELEASES.md, each once"
	if command -v sha256sum >/dev/null 2>&1; then
		(cd "$dir" && sha256sum --check SHA256SUMS)
	else
		(cd "$dir" && shasum -a 256 --check SHA256SUMS)
	fi
}

main() {
	local cmd=${1:-}
	if [ $# -gt 0 ]; then
		shift
	fi
	case "$cmd" in
	version)
		[ $# -eq 1 ] || die "usage: version MANIFEST"
		cmd_version "$1"
		;;
	decide)
		[ $# -eq 6 ] || die "usage: decide MANIFEST LOG BRANCHES PULLS REPO OWN"
		cmd_decide "$1" "$2" "$3" "$4" "$5" "$6"
		;;
	own-branch)
		[ $# -eq 2 ] || die "usage: own-branch COMMITS FILES"
		cmd_own_branch "$1" "$2"
		;;
	same-head)
		[ $# -eq 2 ] || die "usage: same-head DECIDED FETCHED"
		cmd_same_head "$1" "$2"
		;;
	verify-resume)
		[ $# -eq 6 ] || die "usage: verify-resume MANIFEST VERSION FRESH_CATALOG BRANCH_CATALOG BASE_LOG BRANCH_LOG"
		cmd_verify_resume "$1" "$2" "$3" "$4" "$5" "$6"
		;;
	verify-sums)
		[ $# -eq 1 ] || die "usage: verify-sums DIR"
		cmd_verify_sums "$1"
		;;
	own-pulls)
		[ $# -eq 3 ] || die "usage: own-pulls PULLS REPO BRANCH"
		own_pulls "$1" "$2" "$3"
		;;
	drift-state)
		[ $# -eq 5 ] || die "usage: drift-state PULLS REPO BRANCH NOW_EPOCH MAX_DAYS"
		cmd_drift_state "$1" "$2" "$3" "$4" "$5"
		;;
	has-entry)
		[ $# -eq 2 ] || die "usage: has-entry LOG VERSION"
		cmd_has_entry "$1" "$2"
		;;
	stub)
		[ $# -eq 3 ] || die "usage: stub MANIFEST VERSION LOG"
		cmd_stub "$1" "$2" "$3"
		;;
	check-entry)
		[ $# -eq 2 ] || die "usage: check-entry LOG VERSION"
		cmd_check_entry "$1" "$2"
		;;
	pr-body)
		[ $# -eq 3 ] || die "usage: pr-body VERSION OLD_CATALOG NEW_CATALOG"
		cmd_pr_body "$1" "$2" "$3"
		;;
	analysis-summary)
		[ $# -eq 2 ] || die "usage: analysis-summary FILE VERSION"
		cmd_analysis_summary "$1" "$2"
		;;
	analysis-annotation)
		[ $# -eq 2 ] || die "usage: analysis-annotation FILE VERSION"
		cmd_analysis_annotation "$1" "$2"
		;;
	*)
		die "usage: flutter-release-branch.sh version|decide|own-branch|same-head|verify-resume|verify-sums|own-pulls|drift-state|has-entry|stub|check-entry|pr-body|analysis-summary|analysis-annotation ..."
		;;
	esac
}

main "$@"
