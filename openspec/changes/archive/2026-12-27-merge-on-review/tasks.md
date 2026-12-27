# Tasks: merge-on-review

Статус отражают чекбоксы: `[ ]` — не начато, `[x]` — выполнено.

## 1. Правила и роли

- [x] 1.1 `AGENTS.md`: Protected branches — merge по `approve` ревьюера и зелёному обязательному CI, `--admin` запрещён; Multi-agent pipeline — семь имён ролей, строгое ревью, строка Pipeline; Tracker hygiene, Design patterns, Operating rules, Gates, Economy rules. Проверка: поиск упразднённых имён по `AGENTS.md` (`git grep -n -i -w`, список имён — в брифе задачи) пуст
- [x] 1.2 Роли `.agents/roles`: `reviewer` — строгое ревью и ревью спеки и дизайна, `architect` — исследование и запись, `tester` — расследование, `orchestrator` — merge, стадии, бюджеты, имя роли в запуске, `auditor`; файл упразднённой роли удалён. Проверка: `ls .agents/roles` — architect, auditor, engineer, orchestrator, reviewer, strategist, tester
- [x] 1.3 Агенты `.zcode/agents` и `.claude/agents`: набор из шести имён, `tester.md` создан, определения упразднённых запусков удалены, в `.zcode/agents` у всех `thoughtLevel: high`. Проверка: `ls .zcode/agents .claude/agents`
- [x] 1.4 Скиллы: `agent-team` (стадии без `critique`, диспетчеризация по именам ролей, merge без вопроса, бюджеты), `agent-team/references/handoffs.md` (описание задачи начинается с имени роли), `simplicity-check`. Проверка: поиск упразднённых имён по `.agents` пуст
- [x] 1.5 Остальные md с упразднёнными именами или прежним правилом merge; не трогать `openspec/changes/archive`, `complete-authorization`, `unify-config-observability` — их правит оркестратор. Проверка: поиск упразднённых имён по репозиторию с этими исключениями и без `openspec/specs/agent-workflow/spec.md` пуст

## 2. Проверка

- [x] 2.1 `openspec validate merge-on-review --strict && openspec validate --all --strict` — зелёные
- [x] 2.2 Сценарии дельты сверены с файлами: «Merge по ревью без вопроса владельцу» → Protected branches и раздел «Конвейер» скилла; «Строгий перечень в вердикте» → роль `reviewer`; «Единое имя роли» → роль `orchestrator` и `handoffs.md`; «Await-merge» → таблица стадий скилла

## Workflow follow-up

- PR мержится оркестратором по `approve` ревьюера и зелёному обязательному CI — первое применение нового правила; владелец получает отчёт постфактум.
- Заархивировать change, дельту перенести в основную спеку `agent-workflow`: упразднённые имена уходят из `openspec/specs/agent-workflow/spec.md` только на этом шаге.
