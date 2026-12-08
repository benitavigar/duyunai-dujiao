-- Run after the new server starts. Preserve past procurement references.
\set ON_ERROR_STOP on
BEGIN;
SET LOCAL lock_timeout='5s';
LOCK TABLE site_connections, product_mappings, procurement_orders IN SHARE ROW EXCLUSIVE MODE;
DO $$
BEGIN
  IF EXISTS (
    SELECT 1 FROM procurement_orders po JOIN site_connections c ON c.id=po.connection_id
    WHERE c.protocol='hongyunai-unified' AND po.status NOT IN ('completed','failed','canceled')
  ) OR EXISTS (
    SELECT 1 FROM product_mappings m JOIN site_connections c ON c.id=m.connection_id
    JOIN products p ON p.id=m.local_product_id
    WHERE c.protocol='hongyunai-unified' AND m.deleted_at IS NULL AND p.is_active AND p.deleted_at IS NULL
  ) THEN RAISE EXCEPTION 'Legacy connection has active business; inspect before retiring'; END IF;
END $$;
UPDATE sku_mappings s SET upstream_is_active=false,deleted_at=now(),updated_at=now()
FROM product_mappings m JOIN site_connections c ON m.connection_id=c.id
WHERE c.protocol='hongyunai-unified' AND s.product_mapping_id=m.id AND s.deleted_at IS NULL;
UPDATE product_mappings m SET is_active=false,deleted_at=now(),updated_at=now()
FROM site_connections c WHERE m.connection_id=c.id AND c.protocol='hongyunai-unified' AND m.deleted_at IS NULL;
UPDATE site_connections SET status='disabled',api_key='',api_secret='',deleted_at=now(),updated_at=now()
WHERE protocol='hongyunai-unified' AND deleted_at IS NULL;
INSERT INTO site_connections(name,base_url,protocol,api_key,api_secret,status,created_at,updated_at)
SELECT v.name,v.base_url,v.protocol,'','','pending',now(),now()
FROM (VALUES ('HongyunAI v3','https://hongyunai.pro/api/v3','hongyunai-v3'),
             ('HHYY','https://aihhyy.com/api','hhyy')) v(name,base_url,protocol)
WHERE NOT EXISTS (SELECT 1 FROM site_connections c WHERE c.protocol=v.protocol AND c.deleted_at IS NULL);
COMMIT;
