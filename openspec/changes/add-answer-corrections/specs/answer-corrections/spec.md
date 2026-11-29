# Spec Delta

## Purpose
Let specialists correct the assistant so that the current conversation and later versions get better in a way that can be measured.

## ADDED Requirements

### Requirement: Correct an answer
The system SHALL let the specialist attach a correction to an answer and SHALL use it in the rest of that session.

#### Scenario: Correction is used
- **WHEN** the specialist corrects a root cause and asks for a merchant reply
- **THEN** the reply follows the correction

### Requirement: Turn corrections into checked improvements
The system SHALL export a correction as an eval case or as a knowledge-base draft, and MUST NOT change the knowledge base without a person's review.

#### Scenario: Export as an eval case
- **WHEN** the specialist exports a corrected answer
- **THEN** the case holds the conversation, the expected facts and no card data

#### Scenario: No silent learning
- **WHEN** a correction is saved in one session
- **THEN** other sessions are unaffected until the reviewed document or rule is merged
