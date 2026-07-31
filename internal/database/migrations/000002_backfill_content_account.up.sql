-- 修复旧版下载任务创建流程遗漏的 Content ↔ Account 关联。
-- 平台适配器在同一次构建中使用同一个毫秒时间戳创建 Content 和 Account；
-- 仅当该时间戳在双方都唯一时回填，避免对歧义数据进行猜测。
INSERT INTO `content_account` (`content_id`, `account_id`, `role`, `created_at`)
SELECT
  c.`id`,
  a.`id`,
  'owner',
  c.`created_at`
FROM `content` AS c
JOIN `account` AS a
  ON a.`platform_id` = c.`platform_id`
  AND a.`created_at` = c.`created_at`
  AND a.`deleted_at` IS NULL
WHERE c.`deleted_at` IS NULL
  AND NOT EXISTS (
    SELECT 1
    FROM `content_account` AS ca
    WHERE ca.`content_id` = c.`id`
      AND ca.`account_id` = a.`id`
  )
  AND (
    SELECT COUNT(*)
    FROM `account` AS a2
    WHERE a2.`platform_id` = c.`platform_id`
      AND a2.`created_at` = c.`created_at`
      AND a2.`deleted_at` IS NULL
  ) = 1
  AND (
    SELECT COUNT(*)
    FROM `content` AS c2
    WHERE c2.`platform_id` = a.`platform_id`
      AND c2.`created_at` = a.`created_at`
      AND c2.`deleted_at` IS NULL
  ) = 1;
