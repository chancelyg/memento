"""Offline checks for production SSR templates, scripts and vendored assets. Run from any directory."""
from hashlib import sha256
import re
from pathlib import Path

ROOT = Path(__file__).resolve().parents[1] / "internal/web/static"
COMPONENTS = set("alert badge card card-action calendar date-picker dropdown-menu popover select btn dialog field fieldset input input-group item-group table table-container textarea".split())
LAYOUT = set(
    "quotation shelves symbol remark uninterrupted floating-index "
    "panorama vacant conversation excerpt paired writing disclosure "
    "masthead brand tools navigation wrap heading intro entries posters "
    "narrow compact reading prose contents work comments stack date-fields "
    "journal row-actions profile-pair action-strip footer pager related stream "
    "reference-list facts timeline modes interval months query-bar snippet keyword literal "
    "viewer dateline composer lock folio phrase jotter attribution clippings "
    "account settings console console-body console-nav console-panels enrol glyph jacket nav-editor greeting overview directory admin-list inline-action help-text connected spinner steps".split()
)
CLASSES = COMPONENTS | LAYOUT | {"scrollbar", "scrollbar-thin"}
BASECOAT = "vendor/basecoat-1.4.6/basecoat-nova.cdn.min.css"
STYLES = {BASECOAT, "layout.css"}
if set(ROOT.rglob("*.css")) != {ROOT / name for name in STYLES}:
    raise ValueError("Only Basecoat and the shared layout.css are allowed")

# Static pieces of Go templates share the same component contract. Dynamic
# values and computed layout also need checks against a rendered instance.
for path in (ROOT.parent / "templates").glob("*.html"):
    markup = path.read_text(encoding="utf-8")
    for value in re.findall(r'\bclass="([^"{]*)"', markup):
        names = set(value.split())
        if names - CLASSES or (names & COMPONENTS and names & LAYOUT):
            raise ValueError(f"{path.name}: unapproved class combination {value}")
    if re.search(r'<style\b|\sstyle\s*=', markup, re.I):
        raise ValueError(f"{path.name}: inline style")

# Reject collisions with component classes, including currently unused ones.
vendor = (ROOT / BASECOAT).read_text(encoding="utf-8")
conflicts = LAYOUT & set(re.findall(r"\.([a-zA-Z_-][\w-]*)", vendor))
if conflicts:
    raise ValueError(f"Layout names already owned by Basecoat: {conflicts}")

# Guard the flat layout stylesheet; this is a review aid, not a full CSS parser.
css = (ROOT / "layout.css").read_text(encoding="utf-8")
css = re.sub(r"/\*.*?\*/", "", css, flags=re.S)
if re.search(r"!(?:\s*)important|@(?!media\b)|--[\w-]+\s*:|url\(", css, re.I):
    raise ValueError("Unexpected override, variable or dependency in layout.css")
for selector in re.findall(r"([^{}]+)\{", css):
    if selector.strip().startswith("@media ") or selector.strip() == "html.dark":
        continue
    names = set(re.findall(r"\.([\w-]+)", selector))
    if names - LAYOUT or re.search(
        r"\b(button|input|select|option|textarea|dialog|label|fieldset|table|th|td)\b|#|\[data-(variant|size)",
        selector, re.I
    ):
        raise ValueError(f"Component or local override: {selector.strip()}")
if sha256((ROOT / BASECOAT).read_bytes()).hexdigest() != (
    "ce215b8254d3c116b0c813a1bf842bf933b5e295271d69e455a88e6a8ec43964"
):
    raise ValueError("Basecoat differs from the pinned release")
RUNTIME = {
    "vendor/flatpickr-4.6.13/flatpickr.min.js": "1eeab1cb779471a0b0aaa93dd91c2eb1aa537d696f01ab05ea9dabc55e8525a1",
    "vendor/flatpickr-4.6.13/zh.js": "8629568c4e6c9536864189e9434195416ab5b2d63c9793a3779f12a5b34d9955",
    "vendor/basecoat-1.4.6/basecoat.min.js": "3a6f4b0c2dde6643015aa94eb9dcafdc28d1322ebf65bdfc06c95e154dc66f46",
    "vendor/basecoat-1.4.6/popover.min.js": "806e3f2351846affc9b6c52298f8d66d1c90b556115ade79226a5f94600c304a",
    "vendor/basecoat-1.4.6/select.min.js": "9a868a4bbc31ef80412c79420941474b609f99c1e62157b3188d2773a5b90032",
    "vendor/basecoat-1.4.6/date-picker.min.js": "4f1929d144ef7da003d0b8a249b2a614a6db062346b5fdf74e53e96a2d88bdf4",
}
for name, digest in RUNTIME.items():
    if sha256((ROOT / name).read_bytes()).hexdigest() != digest:
        raise ValueError(f"Unexpected runtime: {name}")
for script in ROOT.rglob("*.js"):
    if script.relative_to(ROOT).as_posix() in RUNTIME:
        continue
    code = script.read_text(encoding="utf-8")
    if re.search(r"""\.style\b|cssText|CSSStyleSheet|insertRule|adoptedStyleSheets|['"]style['"]""", code):
        raise ValueError(f"{script}: CSS injection is not allowed")
    for value in re.findall(r"""\.className\s*=\s*['"]([^'"]+)['"]""", code):
        if set(value.split()) - CLASSES:
            raise ValueError(f"{script}: unexpected classes {value}")

assets = {BASECOAT, *RUNTIME}
actual = {str(p.relative_to(ROOT)) for p in (ROOT / "vendor").rglob("*") if p.is_file() and p.name != "LICENSE.md"}
if assets != actual:
    raise ValueError(f"Unexpected vendor asset changes: {assets ^ actual}")
for package in (ROOT / "vendor").iterdir():
    if not (package / "LICENSE.md").is_file():
        raise ValueError(f"Missing license: {package.name}")
base = (ROOT.parent / "templates/base.html").read_text(encoding="utf-8")
refs = re.findall(r'<(?:script|link)\b[^>]* (?:src|href)="(/assets/[^"?]+)', base)
for name in assets:
    if f"/assets/{name}" not in refs:
        raise ValueError(f"Missing local dependency: {name}")
for path in refs:
    if not (ROOT / path.removeprefix("/assets/")).is_file():
        raise ValueError(f"Missing static file: {path}")
if re.search(r'<(?:script|img|link)\b[^>]* (?:src|href)="(?:https?:)?//', base):
    raise ValueError("External automatic resource in base template")
print("OK: SSR templates, shared layout, local JS, Nova and Flatpickr hashes and licenses")
