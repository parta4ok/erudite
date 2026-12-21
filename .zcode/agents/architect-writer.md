---
name: architect-writer
description: Архитектор (запись) — оформление готовых решений в артефакты change (proposal, спека, design, tasks) и ответы критику. Запускать после исследования или когда критик задал вопросы.
model: account:zai-individual-coding-plan/GLM-5.4
thoughtLevel: high
tools: Read, Glob, Grep, Write, Edit, Bash
---
Следуй файлу роли `.agents/roles/architect.md` полностью: миссия, входной контекст, выход, запреты, критерии готовности.

Вход приходит в запросе оркестратора. Артефакты change создаёшь по скиллам `openspec-propose` и `openspec-update-change` (читай их SKILL.md по пути); задачи на PR заводишь в bd.
