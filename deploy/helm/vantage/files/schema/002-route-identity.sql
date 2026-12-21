-- 002: schema version 2 to 3. Completes the identity of a peer and of a route.
--
--   peer_rd       which VRF or other instance the peer belongs to
--   peer_session  which of the peer's BGP sessions sent the row
--   nlri_hash     the parts of the NLRI that have no column (EVPN, link-state)
--   attr_link_*   TLV 258 from the BGP-LS Attribute (ls_links)
--   seq           where in its session an End-of-RIB marker came (eor_current)
--
-- Metadata only: every column is new and empty in existing rows, and appending
-- a new column to a sorting key rewrites no part. It is safe against a live
-- archive.
--
-- Stop vantage-writer and vantage-api first (both refuse to start against a
-- version they were not built for), apply this, then start the version 3
-- images, collectors included. A row's identity is only as complete as the
-- writer and collector that made it, so restart every collector: its routers
-- reconnect and send their tables again under a new session. Until then a VRF
-- peer's older rows stay in current state beside its new ones.
--
-- History already stored keeps what it was stored with. In particular, two
-- peers in different VRFs with one address cannot be told apart in it.

ALTER TABLE vantage.route_unicast
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32;

ALTER TABLE vantage.route_vpn
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32;

ALTER TABLE vantage.route_evpn
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    ADD COLUMN IF NOT EXISTS nlri_hash UInt64,
    MODIFY ORDER BY (router_ip, peer_ip, rib, ts_router, stream_seq, route_type, rd, prefix, mac, ip, ethernet_tag, esi, path_id, is_withdraw, nlri_hash);

ALTER TABLE vantage.ls_events
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32;

ALTER TABLE vantage.ls_nodes
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    ADD COLUMN IF NOT EXISTS nlri_hash UInt64,
    MODIFY ORDER BY (router_ip, peer_ip, rib, ts_router, stream_seq, protocol, identifier, asn, bgpls_id, area, router_id, is_withdraw, nlri_hash);

ALTER TABLE vantage.ls_links
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    ADD COLUMN IF NOT EXISTS nlri_hash UInt64,
    ADD COLUMN IF NOT EXISTS attr_link_local_id UInt32,
    ADD COLUMN IF NOT EXISTS attr_link_remote_id UInt32,
    MODIFY ORDER BY (router_ip, peer_ip, rib, ts_router, stream_seq, protocol, identifier, local_asn, local_bgpls_id, local_area, local_router_id, remote_asn, remote_bgpls_id, remote_area, remote_router_id, local_ifaddr, remote_ifaddr, link_local_id, link_remote_id, is_withdraw, nlri_hash);

ALTER TABLE vantage.ls_prefixes
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    ADD COLUMN IF NOT EXISTS nlri_hash UInt64,
    MODIFY ORDER BY (router_ip, peer_ip, rib, ts_router, stream_seq, protocol, identifier, asn, bgpls_id, area, router_id, prefix, prefix_len, is_withdraw, nlri_hash);

ALTER TABLE vantage.peer_events
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32;

ALTER TABLE vantage.eor_events
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32;

ALTER TABLE vantage.stats_events
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32;

ALTER TABLE vantage.route_unicast_current
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    MODIFY ORDER BY (collector_id, router_ip, session_id, peer_ip, rib, family, prefix, path_id, peer_rd);

ALTER TABLE vantage.route_vpn_current
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    MODIFY ORDER BY (collector_id, router_ip, session_id, peer_ip, rib, family, rd, prefix, path_id, peer_rd);

ALTER TABLE vantage.route_evpn_current
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    ADD COLUMN IF NOT EXISTS nlri_hash UInt64,
    MODIFY ORDER BY (collector_id, router_ip, session_id, peer_ip, rib, route_type, rd, prefix, mac, ip, ethernet_tag, esi, path_id, peer_rd, nlri_hash);

ALTER TABLE vantage.ls_nodes_current
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    ADD COLUMN IF NOT EXISTS nlri_hash UInt64,
    MODIFY ORDER BY (collector_id, router_ip, session_id, peer_ip, rib, protocol, identifier, asn, bgpls_id, area, router_id, peer_rd, nlri_hash);

ALTER TABLE vantage.ls_links_current
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    ADD COLUMN IF NOT EXISTS nlri_hash UInt64,
    ADD COLUMN IF NOT EXISTS attr_link_local_id UInt32,
    ADD COLUMN IF NOT EXISTS attr_link_remote_id UInt32,
    MODIFY ORDER BY (collector_id, router_ip, session_id, peer_ip, rib, protocol, identifier, local_asn, local_bgpls_id, local_area, local_router_id, remote_asn, remote_bgpls_id, remote_area, remote_router_id, local_ifaddr, remote_ifaddr, link_local_id, link_remote_id, peer_rd, nlri_hash);

ALTER TABLE vantage.ls_prefixes_current
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    ADD COLUMN IF NOT EXISTS nlri_hash UInt64,
    MODIFY ORDER BY (collector_id, router_ip, session_id, peer_ip, rib, protocol, identifier, asn, bgpls_id, area, router_id, prefix, prefix_len, peer_rd, nlri_hash);

ALTER TABLE vantage.peer_current
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32;

ALTER TABLE vantage.eor_current
    ADD COLUMN IF NOT EXISTS peer_rd LowCardinality(String),
    ADD COLUMN IF NOT EXISTS peer_session UInt32,
    ADD COLUMN IF NOT EXISTS seq UInt64,
    MODIFY ORDER BY (collector_id, router_ip, session_id, peer_ip, rib, family, peer_rd, peer_session, seq);

-- The other current tables' views are SELECT *, which reads the new columns
-- without being changed.
ALTER TABLE vantage.eor_current_mv MODIFY QUERY
SELECT collector_id, router_ip, peer_ip, rib, session_id, family, peer_rd, peer_session, seq
FROM vantage.eor_events;

ALTER TABLE vantage.eor_current_ls_mv MODIFY QUERY
SELECT collector_id, router_ip, peer_ip, rib, session_id, 'ls' AS family, peer_rd, peer_session, seq
FROM vantage.ls_events WHERE end_of_rib = 1;

-- When each peer session's table dump ended. A router sends its whole table
-- when a BMP or BGP session starts, and those rows are not route changes.
--
-- dump_marks holds the seq of the first End-of-RIB marker, by 'rib/family':
-- seq counts within one peer view, so a route with a higher seq came after
-- the dump. Many routers never send the marker for the dump that starts a BMP
-- session (IOS-XE and NX-OS among them), so dump_until is ten minutes
-- after the Peer Up, for the views that have no mark.
--
-- It reads history and not the current tables, so that a superseded session
-- can still be judged. A session whose Peer Up has expired began before any
-- row still stored: dump_until is then 1970, and none of its rows are a dump.
--
-- Read by query/ and by the churn dashboards, so that one definition of a
-- dump serves both.
CREATE VIEW IF NOT EXISTS vantage.table_dumps AS
SELECT collector_id, router_ip, peer_ip, peer_rd, session_id, peer_session,
       minMap(map(view, seq))                               AS dump_marks,
       minIf(ts_collector, view = '') + INTERVAL 10 MINUTE  AS dump_until
FROM
(
    SELECT collector_id, router_ip, peer_ip, peer_rd, session_id, peer_session,
           '' AS view, toUInt64(0) AS seq, ts_collector
    FROM vantage.peer_events WHERE kind = 'up'
    UNION ALL
    SELECT collector_id, router_ip, peer_ip, peer_rd, session_id, peer_session,
           concat(toString(rib), '/', toString(family)) AS view, seq, ts_collector
    FROM vantage.eor_events WHERE seq > 0
)
GROUP BY collector_id, router_ip, peer_ip, peer_rd, session_id, peer_session;

INSERT INTO vantage.schema_version (version)
SELECT 3 WHERE (SELECT max(version) FROM vantage.schema_version) < 3;
