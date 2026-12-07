-- 后台「立即刷单」的时间锚点：记录点击时刻，让该水域的订单从这一刻重新计时。
-- 没有记录的水域沿用确定性相位，行为不变。
CREATE TABLE IF NOT EXISTS cafe_bounty_refresh(
    level_key TEXT PRIMARY KEY,
    refreshed_at INTEGER NOT NULL,
    refreshed_by TEXT NOT NULL DEFAULT '',
    refreshed_ts REAL NOT NULL DEFAULT 0
);
