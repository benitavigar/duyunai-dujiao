"""Stage or activate the reviewed December catalog in PostgreSQL using local psql auth.

Run as the DB operator. --check rolls back, --stage leaves the new entries hidden.
--activate atomically archives only the reviewed old listings and exposes the new
zero-stock entries. Existing card rows, order items and historical IDs are retained.
"""
import argparse
import json
import subprocess
from pathlib import Path


def run():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("mode", choices=["check", "stage", "activate"])
    parser.add_argument("database")
    args = parser.parse_args()
    snapshot = Path(__file__).with_name("jzai-20261208.json")
    doc = json.loads(snapshot.read_text(encoding="utf-8"))
    if (len(doc["products"]), len(doc["categories"]), sum(len(p["skus"]) for p in doc["products"])) != (22, 8, 54):
        raise SystemExit("Unexpected or incomplete catalog")
    for group in (doc["products"], doc["categories"]):
        for row in group:
            labels = row.get("title", row.get("name"))
            if any(not labels.get(k) for k in ("zh-CN", "zh-TW", "en-US")):
                raise SystemExit("Incomplete catalog translations")
    packed = json.dumps(doc, ensure_ascii=False).encode().hex()
    sql = """
BEGIN;
SET LOCAL lock_timeout='5s';
LOCK TABLE categories, products, product_skus IN SHARE ROW EXCLUSIVE MODE;
CREATE TEMP TABLE catalog_snapshot ON COMMIT DROP AS
SELECT convert_from(decode('%s','hex'),'UTF8')::jsonb AS payload;
DO $body$
DECLARE d jsonb; c jsonb; p jsonb; s jsonb; cat bigint; prod bigint;
        tag text; sk text; ord integer := 23; skuord integer; existing integer;
BEGIN
 SELECT payload INTO d FROM catalog_snapshot;
 SELECT count(*) INTO existing FROM products WHERE slug LIKE 'jz-dec26-p-%%';
 IF existing NOT IN (0,22) THEN RAISE EXCEPTION 'Partial batch exists'; END IF;
 IF existing=22 THEN
   IF (SELECT count(*) FROM products WHERE deleted_at IS NULL AND NOT is_active AND slug LIKE 'jz-dec26-p-%%')<>22 THEN
     RAISE EXCEPTION 'Batch already published or modified';
   END IF;
 ELSE
   FOR c IN SELECT value FROM jsonb_array_elements(d->'categories') LOOP
     INSERT INTO categories(parent_id,slug,name_json,icon,sort_order,is_active,created_at)
     VALUES(0,'jz-dec26-c-'||(c->>'id'),c->'name','',(c->>'sort_order')::int,false,now());
   END LOOP;
   FOR p IN SELECT value FROM jsonb_array_elements(d->'products') LOOP
     ord := ord - 1;
     SELECT id INTO STRICT cat FROM categories WHERE slug='jz-dec26-c-'||(p->>'category_id');
     tag := 'jz-dec26-p-'||(p->>'source_id');
     INSERT INTO products(category_id,slug,title_json,seo_meta_json,description_json,content_json,instructions_json,
         price_amount,wholesale_prices,images,tags,purchase_type,fulfillment_type,manual_form_schema_json,
         is_active,sort_order,created_at,updated_at)
     VALUES(cat,tag,p->'title','{}','{}','{}','{}',(p->>'price')::numeric,'[]',
         json_build_array('/uploads/catalog-dec26/'||(p->>'source_id')||'.svg'),'[]',
         'guest','auto','{}',false,ord,now(),now()) RETURNING id INTO prod;
     skuord := 100;
     FOR s IN SELECT value FROM jsonb_array_elements(p->'skus') LOOP
       sk := CASE WHEN jsonb_array_length(p->'skus')=1 THEN 'DEFAULT' ELSE 'JZ-'||(s->>'source_id') END;
       INSERT INTO product_skus(product_id,sku_code,spec_values_json,price_amount,is_active,sort_order,created_at,updated_at)
       VALUES(prod,sk,s->'label',(s->>'price')::numeric,(s->>'source_active')::boolean,skuord,now(),now());
       skuord := skuord-1;
     END LOOP;
   END LOOP;
 END IF;
 IF (SELECT count(*) FROM product_skus k JOIN products p ON p.id=k.product_id
     WHERE p.slug LIKE 'jz-dec26-p-%%' AND k.deleted_at IS NULL)<>54 THEN RAISE EXCEPTION 'Incomplete SKU set'; END IF;
 IF (SELECT count(*) FROM categories WHERE slug LIKE 'jz-dec26-c-%%' AND deleted_at IS NULL)<>8 THEN
     RAISE EXCEPTION 'Incomplete category set'; END IF;
END $body$;
""" % packed
    if args.mode in ("activate", "check"):
        sql += """
DO $body$
BEGIN
 IF (SELECT array_agg(id ORDER BY id) FROM products WHERE deleted_at IS NULL AND slug NOT LIKE 'jz-dec26-p-%')
    IS DISTINCT FROM ARRAY[1,2,3,4,5,6,7,8,9,11,12,13]::bigint[] OR
    (SELECT array_agg(id ORDER BY id) FROM categories WHERE deleted_at IS NULL AND slug NOT LIKE 'jz-dec26-c-%')
    IS DISTINCT FROM ARRAY[1,2,3]::bigint[] THEN RAISE EXCEPTION 'Original catalog changed; recheck'; END IF;
 IF EXISTS (SELECT 1 FROM orders WHERE deleted_at IS NULL AND status NOT IN ('completed','canceled','refunded'))
    OR EXISTS (SELECT 1 FROM card_secrets WHERE status IN ('reserved','locked') AND deleted_at IS NULL)
    OR EXISTS (SELECT 1 FROM card_secrets k JOIN products p ON k.product_id=p.id WHERE p.slug LIKE 'jz-dec26-p-%')
    THEN RAISE EXCEPTION 'Orders or inventory changed; recheck'; END IF;
END $body$;
UPDATE products SET is_active=false,deleted_at=now(),updated_at=now()
 WHERE id IN (1,2,3,4,5,6,7,8,9,11,12,13) AND deleted_at IS NULL;
UPDATE categories SET is_active=false,deleted_at=now() WHERE id IN (1,2,3) AND deleted_at IS NULL;
UPDATE categories SET is_active=true WHERE slug LIKE 'jz-dec26-c-%' AND deleted_at IS NULL;
UPDATE products SET is_active=true,updated_at=now() WHERE slug LIKE 'jz-dec26-p-%' AND deleted_at IS NULL;
"""
    sql += "ROLLBACK;" if args.mode == "check" else "COMMIT;"
    subprocess.run(["psql", "-X", "-v", "ON_ERROR_STOP=1", "-d", args.database], input=sql.encode(), check=True)


if __name__ == "__main__":
    run()
