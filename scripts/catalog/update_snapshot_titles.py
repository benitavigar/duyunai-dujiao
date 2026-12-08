"""Copy the reviewed three-language titles to the imported products only.

Use as the local PostgreSQL operator. Without --apply the transaction rolls
back. --apply writes a private, pre-update JSONL backup in --backup-dir.
"""
import argparse
import json
from pathlib import Path
import subprocess
import tempfile


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("database")
    parser.add_argument("--apply", action="store_true")
    parser.add_argument("--backup-dir", type=Path)
    args = parser.parse_args()
    if args.apply and not args.backup_dir:
        parser.error("--apply requires --backup-dir")
    items = json.loads(Path(__file__).with_name("jzai-20261208.json").read_text(encoding="utf-8"))["products"]
    titles = {f"jz-dec26-p-{item['source_id']}": item["title"] for item in items}
    locales = {"zh-CN", "zh-TW", "en-US"}
    if len(titles) != 22 or len(items) != 22 or not all(
        set(title) == locales and all(isinstance(v, str) and v.strip() for v in title.values())
        for title in titles.values()
    ):
        raise ValueError("Incomplete or duplicate titles in reviewed catalog")
    payload = json.dumps(titles, ensure_ascii=False).encode("utf-8").hex()
    sql = f"""
BEGIN;
SET LOCAL lock_timeout = '5s';
CREATE TEMP TABLE wanted ON COMMIT DROP AS
SELECT key AS slug, value AS title FROM jsonb_each(convert_from(decode('{payload}','hex'),'UTF8')::jsonb);
DO $$
BEGIN
    PERFORM p.id FROM products p JOIN wanted w USING(slug) WHERE p.deleted_at IS NULL FOR UPDATE OF p;
    IF (SELECT count(*) FROM products p JOIN wanted w USING(slug) WHERE p.deleted_at IS NULL) <> 22 THEN
        RAISE EXCEPTION 'Expected 22 live source ID matches';
    END IF;
END $$;
"""
    folder = None
    if args.apply:
        folder = Path(tempfile.mkdtemp(prefix="titles-", dir=args.backup_dir))
        # psql writes one JSON object per row using CSV and non-JSON separator
        # characters. No data from orders, cards or customer tables is read.
        sql += r"""\copy (SELECT jsonb_build_object('id',p.id,'slug',p.slug,'title',p.title_json)::text FROM products p JOIN wanted w USING(slug) ORDER BY p.id) TO 'previous.jsonl' WITH (FORMAT csv, DELIMITER E'\x01', QUOTE E'\x02')
"""
    sql += """
UPDATE products p
SET title_json = COALESCE(p.title_json::jsonb, '{}'::jsonb) || w.title, updated_at=now()
FROM wanted w
WHERE p.slug=w.slug AND p.deleted_at IS NULL AND NOT (p.title_json::jsonb @> w.title);
DO $$
BEGIN
    IF (SELECT count(*) FROM products p JOIN wanted w USING(slug)
        WHERE p.deleted_at IS NULL AND p.title_json::jsonb @> w.title) <> 22 THEN
        RAISE EXCEPTION 'Updated titles differ from manifest';
    END IF;
END $$;
"""
    sql += "COMMIT;" if args.apply else "ROLLBACK;"
    subprocess.run(["psql", "-X", "-v", "ON_ERROR_STOP=1", "-d", args.database],
                   input=sql.encode(), cwd=folder, check=True)
    if folder:
        print(f"Previous titles: {folder / 'previous.jsonl'}")


if __name__ == "__main__":
    main()
