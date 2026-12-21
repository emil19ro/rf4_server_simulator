-- 比赛系统：报名费与确认成绩所需的成员字段、成绩快照的奖金/渔获明细，
-- 以及结算严格过滤所需的渔获装备快照。
ALTER TABLE competition_member ADD COLUMN confirmed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE competition_member ADD COLUMN paid_fee INTEGER NOT NULL DEFAULT 0;
ALTER TABLE competition_member ADD COLUMN fee_currency INTEGER NOT NULL DEFAULT 0;
ALTER TABLE competition_member ADD COLUMN fee_day TEXT NOT NULL DEFAULT '';
ALTER TABLE competition_result ADD COLUMN prize INTEGER NOT NULL DEFAULT 0;
ALTER TABLE competition_result ADD COLUMN catches_json TEXT NOT NULL DEFAULT '[]';
ALTER TABLE catch_log ADD COLUMN rod_type INTEGER NOT NULL DEFAULT 0;
ALTER TABLE catch_log ADD COLUMN rod_power INTEGER NOT NULL DEFAULT 0;
ALTER TABLE catch_log ADD COLUMN rig_type INTEGER NOT NULL DEFAULT 0;
