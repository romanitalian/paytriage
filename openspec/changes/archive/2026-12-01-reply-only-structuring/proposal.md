# Proposal: the model writes only the merchant reply

Issue: #8

## Why
A diagnosis ended with a second model call that copied the finished answer into JSON. On the agent set (2026-12-01,
33 recorded diagnoses) it took a median of 15.4 s and about 310 tokens, of which only the merchant reply was new text.

Trimming the evidence bundle was tried first and rejected. Two runs of the compact version made more mistakes in dates
and status codes than the JSON evidence (m_042, pay_W3bh42, pay_Exp031a, pay_Exp036b), and the variant measured without
prompt-cache effects saved 2-3 s of 61 s.

## What Changes
- Code splits the answer into cause, evidence and actions. The model writes only the merchant reply.
- Code tells the reply which payments took money.
- If the answer does not follow the format, the old full call is used.
- The reply filter no longer turns true sentences into false ones and stops more requests to fix Acme Pay's systems.

## Impact
- Affected code: `internal/agent`, `internal/workflow`
- Affected specs: `diagnosis-structure` (new)
- The diagnosis prompt is unchanged.
