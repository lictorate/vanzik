# 弃用说明

[English](../DEPRECATIONS.md) | **简体中文**

本文件是 Vanzik 中即将退出的功能的唯一事实来源。每项弃用都会在引入它的同一次提交中记录于此。

## 如何使用此表

- **feature**：稳定的标识符，也用作传给 `deprecation.Warn(...)` 的键；对于调用它的功能，还会通过 `vanzik_deprecations_used_total{feature="..."}` 暴露。
- **deprecated-in**：开始发出警告的版本。
- **removal-target**：该功能变为错误或被移除的版本。不得悄悄推迟；如果日期变动，请更新本文件并说明原因。
- **migration-path**：用户应改用什么。必须链接到代码、文档或配置片段。
- **owner**：负责跟进移除工作的人员或领域。

在执行移除的版本发布之前，请在采集到的指标中检查 `vanzik_deprecations_used_total`。如果仍有人在使用该功能，请在本文件中明确延长时间表，不要悄悄移除。

下面两个活动条目早于这一约定：在 2.x 中，`audit.migration.v040_to_v041` 和 `audit.backup.v040` 都不调用 `deprecation.Warn`，因此它们不会记录警告，而且无论是否运行，`vanzik_deprecations_used_total` 对它们都保持为 0。该指标不能作为移除它们的依据；请改为检查是否存在无文件头的 v1 审计文件和 `.v040-backup` 文件。

## 活动的弃用项

| feature | deprecated-in | removal-target | migration-path | owner |
|---|---|---|---|---|
| `audit.migration.v040_to_v041` | v0.4.1 | 待定（原为 v0.4.3，但该版本从未发布；截至 v1.0.0 仍在二进制文件中） | 在启动时自动运行（通过 `pkg/migrate/v040_to_v041` 注册，也可通过 `vanzik migrate` 调用）。仍在使用无文件头 v1 审计文件的用户，应在执行移除的版本发布之前完成迁移，无论其重新安排在何时。 | audit |
| `audit.backup.v040` | v0.4.1 | 待定（原为 v0.4.3，但该版本从未发布；截至 v1.0.0 该约定仍然有效） | `.v040-backup` 由 v0.4.0 → v0.4.1 迁移创建，用于支持降级。希望长期保留该备份的运维人员应将其归档到外部。它将与迁移代码一同移除。 | audit |

## 已移除（历史记录）

| feature | deprecated-in | removed-in | 说明 |
|---|---|---|---|
| `policy.time_window_without_require_prior` | v0.4.1（WARNING 日志） | v0.5.0（策略加载硬错误） | 没有 `require_prior` 的 `time_window` 曾是静默的空操作；包含它的策略现在无法加载。请将 `time_window` 与 `require_prior` 搭配使用，或将其移除。参见 [`POLICY_REFERENCE.md`](POLICY_REFERENCE.md#易错点没有-require_prior-的-time_window)。 |

## 从此表中移除条目的规则

条目仅在满足以下条件后，才会从“活动”移至“已移除”：
1. 执行移除的版本已发布。
2. 该代码路径已从主服务器二进制文件中消失。
3. 该版本的 CHANGELOG 条目写明了此项移除。

否则，该条目保留在“活动”中，并更新其 `removal-target`。
