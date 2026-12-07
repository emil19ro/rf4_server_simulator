-- 后台咖啡厅悬赏覆盖：按水域保存 10 个槽位的鱼种、条数、最低重量、
-- 悬赏银币与刷新周期。没有记录的水域继续使用内置报价。
CREATE TABLE IF NOT EXISTS cafe_bounty_water(
    level_key TEXT PRIMARY KEY,
    version INTEGER NOT NULL DEFAULT 1,
    updated_by TEXT NOT NULL DEFAULT '',
    updated_ts REAL NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS cafe_bounty_slot(
    level_key TEXT NOT NULL,
    slot INTEGER NOT NULL,
    species TEXT NOT NULL,
    min_weight_g INTEGER NOT NULL,
    quantity INTEGER NOT NULL,
    reward_cents INTEGER NOT NULL,
    period_seconds INTEGER NOT NULL,
    PRIMARY KEY (level_key, slot)
);
