#!/bin/bash
# Keeps the texts in order. Every text the app shows is a key in Resources/Localizable.xcstrings
# with English and German; the keys share their names with the Windows app's .resw files.
#
#   ./strings.sh    writes Sources/PCNKit/Display/TextKey.swift from the catalog and reports
#                   keys without German, keys whose languages use different placeholders,
#                   and keys of the Windows app that the catalog lacks
#
# Add a text by adding its key to the catalog (in Xcode or by hand), then run this script.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")" && pwd)"

python3 - "$ROOT" <<'PY'
import json, re, sys
root = sys.argv[1]
catalog = json.load(open(f"{root}/Resources/Localizable.xcstrings"))["strings"]
resw = open(f"{root}/../windows/PCN.Tray/Strings/en-US/Resources.resw", encoding="utf-8").read()

def value(entry, language):
    return entry.get("localizations", {}).get(language, {}).get("stringUnit", {}).get("value", "")

def placeholders(text):
    return sorted(re.findall(r"\{[a-z_0-9]+\}", text))

reserved = {"open", "default", "in", "is", "as", "case", "class", "func", "import", "let", "var", "return",
            "switch", "where", "while", "repeat", "internal", "public", "private", "self", "Type", "init"}

def case_name(key):
    words = [w for w in key.split("_") if w]
    name = "".join(w[0].upper() + w[1:] for w in words)
    name = name[0].lower() + name[1:]
    return f"`{name}`" if name in reserved else name

problems = []
cases, seen = [], {}
for key in sorted(catalog, key=str.lower):
    entry = catalog[key]
    en, de = value(entry, "en"), value(entry, "de")
    if not en: problems.append(f"needs English: {key}")
    if not de: problems.append(f"needs German: {key}")
    if en and de and placeholders(en) != placeholders(de):
        problems.append(f"placeholders differ: {key}: {en} / {de}")
    name = case_name(key)
    if name in seen: sys.exit(f"{key} and {seen[name]} would both be TextKey.{name}")
    seen[name] = key
    cases.append(f'    case {name} = "{key}"')
for key in sorted(set(re.findall(r'<data name="([^"]+)"', resw)) - set(catalog)):
    problems.append(f"only in the Windows app: {key}")

swift = """// Written by strings.sh from Resources/Localizable.xcstrings; do not edit by hand.

/// Every text the app shows, by its key in the string catalog. The names are shared with the
/// Windows app; where its words name the PC, this catalog names the Mac.
public enum TextKey: String, Sendable, CaseIterable {
""" + "\n".join(cases) + "\n}\n"
open(f"{root}/Sources/PCNKit/Display/TextKey.swift", "w").write(swift)
print(f"TextKey.swift: {len(cases)} keys")
for p in problems: print(p)
if not problems: print("All texts are in order.")
PY
