# Tasks

## 1. Storage

- [x] 1.1 Migration for `sessions` and `messages`, with cascade delete
- [x] 1.2 Store methods: create, append, list, rename, delete, purge; database tests
- [x] 1.3 Session-wide redaction tokens; test that no card number is stored

## 2. Context

- [x] 2.1 Context builder with a token budget, fact sheet, window and shortened turns; unit tests
- [x] 2.2 Follow-up resolution from session entities
- [x] 2.3 Measure prompt-cache reuse in Ollama across turns (reused: rewording a draft read its prompt in 2.5 s against 20.4 s for the first draft)

## 3. Model flow

- [x] 3.1 Multi-turn ask with per-turn retrieval and citations
- [x] 3.2 Multi-turn diagnosis that reuses evidence and fetches only what is new
- [x] 3.3 Case boundary, merchant reply drafts, one turn at a time

## 4. API and UI

- [x] 4.1 Session endpoints in the OpenAPI contract; streaming and cancellation; contract test
- [x] 4.2 Chat view: session list, messages, sources, stop button; cross-site protection

## 5. Quality and safety

- [x] 5.1 Multi-turn eval set: context kept, entity switch, another case, not in the knowledge base
- [x] 5.2 Injection and card-data cases across turns
- [x] 5.3 Spans per turn without message text; context size and latency on the dashboard
- [x] 5.4 Results table and documentation
