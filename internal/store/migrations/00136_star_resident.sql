-- 明星居民按稳定鱼 ID 保存当前体型，每次实际钓获另存快照。
CREATE TABLE IF NOT EXISTS star_resident(
    fish_id TEXT PRIMARY KEY, species TEXT NOT NULL, name TEXT NOT NULL,
    owner TEXT NOT NULL DEFAULT '', uid INTEGER NOT NULL DEFAULT 0,
    place TEXT NOT NULL DEFAULT '', grade INTEGER NOT NULL DEFAULT 0,
    weight_g INTEGER NOT NULL DEFAULT 0, length_m REAL NOT NULL DEFAULT 0,
    catches INTEGER NOT NULL DEFAULT 0, state INTEGER NOT NULL DEFAULT 1 CHECK(state IN (0,1)),
    created_ts REAL NOT NULL DEFAULT 0, updated_ts INTEGER NOT NULL DEFAULT 0,
    last_catch_ts INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_star_resident_pool ON star_resident(state,species,fish_id);
CREATE TABLE IF NOT EXISTS star_resident_catch(
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    fish_id TEXT NOT NULL REFERENCES star_resident(fish_id),
    catch_guid TEXT NOT NULL, uid INTEGER NOT NULL, caught_ts INTEGER NOT NULL,
    weight_g INTEGER NOT NULL, length_m REAL NOT NULL, bait TEXT NOT NULL DEFAULT '',
    UNIQUE(fish_id,uid,catch_guid)
);
CREATE INDEX IF NOT EXISTS idx_star_resident_catch_fish ON star_resident_catch(fish_id,caught_ts,id);

-- 迁移登记被重置后重跑时，旧表可能已经移除。
CREATE TABLE IF NOT EXISTS named_fish(
    fish_id TEXT PRIMARY KEY, species TEXT NOT NULL, name TEXT NOT NULL, owner TEXT,
    place TEXT, weight_g INTEGER, length_m REAL, grade INTEGER, ts REAL, catches INTEGER NOT NULL DEFAULT 0
);
INSERT INTO star_resident(fish_id,species,name,owner,place,weight_g,length_m,grade,created_ts,updated_ts,catches)
SELECT fish_id,species,name,COALESCE(owner,''),COALESCE(place,''),COALESCE(weight_g,0),
       COALESCE(length_m,0),COALESCE(grade,0),COALESCE(ts,0),CAST(COALESCE(ts,0) AS INTEGER),catches
FROM named_fish WHERE true ON CONFLICT(fish_id) DO NOTHING;

INSERT INTO star_resident_catch(fish_id,catch_guid,uid,caught_ts,weight_g,length_m,bait)
SELECT n.fish_id,c.catch_guid,COALESCE(c.uid,0),CAST(c.ts AS INTEGER),
       COALESCE(c.weight_g,n.weight_g,0),COALESCE(c.length_m,n.length_m,0),COALESCE(c.bait,'')
FROM catch_log c JOIN named_fish n ON n.fish_id=c.catch_guid
WHERE c.source IN ('catch','keep') ORDER BY c.ts,c.id
ON CONFLICT(fish_id,uid,catch_guid) DO NOTHING;

UPDATE star_resident AS s SET
    uid=COALESCE((SELECT uid FROM star_resident_catch WHERE fish_id=s.fish_id ORDER BY caught_ts,id LIMIT 1),0),
    last_catch_ts=COALESCE((SELECT MAX(caught_ts) FROM star_resident_catch WHERE fish_id=s.fish_id),0),
    catches=MAX(catches,(SELECT COUNT(*) FROM star_resident_catch WHERE fish_id=s.fish_id))
WHERE fish_id IN (SELECT fish_id FROM named_fish);
DROP TABLE named_fish;

INSERT OR IGNORE INTO tunables(key,value,updated_by,updated_ts) VALUES
    ('star_resident_recatch_chance','0.05','migration00136',0),
    ('star_resident_growth_per_catch','0.12','migration00136',0);
