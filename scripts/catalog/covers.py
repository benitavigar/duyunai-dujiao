"""Render self-hosted product covers from the reviewed catalog (no remote artwork)."""
import json
import sys
from html import escape
from pathlib import Path

GROUPS = {
    1: ("iOS", "#174544", "#99e0be"),
    2: ("Claude", "#6c3c25", "#ffc2a7"),
    3: ("SMS", "#28436a", "#afd3ff"),
    4: ("Gemini", "#39357f", "#c7c1ff"),
    5: ("Credits", "#3c3968", "#d2c8ff"),
    6: ("Card", "#104c52", "#9adce1"),
    8: ("Grok", "#30353a", "#c8d5df"),
    9: ("Google", "#395439", "#bee5ae"),
}

def render(product):
    group, ink, accent = GROUPS[product["category_id"]]
    title = product["title"]["en-US"]
    prefix = title.split(" (")[0].split(" for ")[0].split(" card ")[0].split(" US ")[0]
    words = prefix.split()
    short = " ".join(words[:3]) if words else group
    return f'''<svg xmlns="http://www.w3.org/2000/svg" width="640" height="360" viewBox="0 0 640 360" role="img">
<title>{escape(title)}</title><rect width="640" height="360" fill="{ink}"/>
<g fill="none" stroke="{accent}" opacity=".30"><circle cx="650" cy="50" r="210"/><circle cx="650" cy="50" r="180"/><circle cx="650" cy="50" r="150"/></g>
<g font-family="Arial,sans-serif"><text x="42" y="62" font-size="17" letter-spacing="3" fill="{accent}">DUYUN AI</text>
<text x="40" y="206" font-weight="700" font-size="{min(55,900//max(1,len(short)))}" fill="#fff">{escape(short)}</text>
<rect x="42" y="248" width="44" height="4" fill="{accent}"/><text x="42" y="303" font-size="23" fill="{accent}">{escape(group)}</text></g></svg>'''

if __name__ == "__main__":
    folder = Path(sys.argv[1])
    folder.mkdir(parents=True, exist_ok=True)
    manifest = json.loads(Path(__file__).with_name("jzai-20261208.json").read_text(encoding="utf-8"))
    for row in manifest["products"]:
        (folder / f'{row["source_id"]}.svg').write_text(render(row), encoding="utf-8")
