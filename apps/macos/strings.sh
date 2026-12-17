#!/bin/bash
# Updates Resources/Localizable.xcstrings with the strings the Swift compiler
# finds in the app's source code. New strings arrive without a German
# translation; open the catalog in Xcode to translate them. Strings that are
# no longer used are marked "stale" and can be deleted there.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"
CATALOG="$ROOT/Resources/Localizable.xcstrings"

swift build --package-path "$ROOT" --product PCNMenuBar >/dev/null

# The compiler writes one .stringsdata file per source file of the app target.
STRINGSDATA=()
while IFS= read -r file; do STRINGSDATA+=("$file"); done < <(
    find "$ROOT/.build" -path "*/Debug/PCNMenuBar-p.build/*" -name "*.stringsdata"
)
if [[ ${#STRINGSDATA[@]} -eq 0 ]]; then
    echo "No .stringsdata files found; did the build system change?" >&2
    exit 1
fi

xcrun xcstringstool sync "$CATALOG" --stringsdata "${STRINGSDATA[@]}"

# Report what still needs a German translation.
python3 - "$CATALOG" <<'PY'
import json, sys
strings = json.load(open(sys.argv[1]))["strings"]
todo = [k for k, v in strings.items()
        if v.get("shouldTranslate", True) and v.get("extractionState") != "stale"
        and "de" not in v.get("localizations", {})]
stale = [k for k, v in strings.items() if v.get("extractionState") == "stale"]
for k in todo: print("needs German:", k)
for k in stale: print("unused (stale):", k)
if not todo and not stale: print("All strings are translated.")
PY
