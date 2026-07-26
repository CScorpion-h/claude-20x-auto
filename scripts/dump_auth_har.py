import json
from pathlib import Path

har = json.loads(Path("claude.ai.har").read_text(encoding="utf-8"))
for e in har["log"]["entries"]:
    url = e["request"]["url"]
    if not any(k in url for k in ("login_methods", "send_magic_link", "verify_magic_link")):
        continue
    req = e["request"]
    print("====", req["method"], url, "status", e["response"]["status"])
    for h in req["headers"]:
        n = h["name"].lower()
        if n.startswith(":"):
            continue
        if n == "cookie":
            names = [p.split("=")[0].strip() for p in h["value"].split(";")]
            print("  cookie names:", names)
            continue
        if any(x in n for x in ("anthropic", "sec-", "user-agent", "accept", "referer", "origin", "activity", "content")):
            print(f"  {h['name']}: {h['value'][:160]}")
    body = (req.get("postData") or {}).get("text") or ""
    if body:
        d = json.loads(body)
        print("  BODY:", json.dumps({k: ("<" + str(type(v).__name__) + " len=" + str(len(str(v))) + ">" if isinstance(v, str) and len(v) > 80 else v) for k, v in d.items()}, ensure_ascii=False)[:1200])
    print()
