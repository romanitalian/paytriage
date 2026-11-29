# answer-corrections Specification

## Purpose

Let specialists correct the assistant so that the current conversation and later versions get better in a way that can be measured.

## Requirements

### Requirement: Correct an answer
The system SHALL let the specialist attach a correction to an answer and SHALL use it in the rest of that session.

#### Scenario: Correction is used
- **WHEN** the specialist corrects a root cause and asks for a merchant reply
- **THEN** the reply follows the correction

#### Scenario: Long conversation
- **WHEN** older turns are shortened
- **THEN** every correction is still kept whole

#### Scenario: Correction disagrees with the data
- **WHEN** a correction contradicts a fact fetched by code
- **THEN** the answer follows the correction and names the fact that disagrees

#### Scenario: Change and remove
- **WHEN** the specialist changes or removes a correction
- **THEN** later answers use the new text, or none

### Requirement: Same protection as messages
The system MUST redact a correction before it is stored or sent to the model, and MUST NOT pass on text in it that addresses the assistant.

#### Scenario: Card number
- **WHEN** a correction contains a valid card number
- **THEN** neither the model, the database nor an export holds it

### Requirement: Turn corrections into checked improvements
The system SHALL export a correction as an eval case or as a knowledge-base draft, and MUST NOT change the knowledge base without a person's review.

#### Scenario: Export as an eval case
- **WHEN** the specialist exports a corrected answer
- **THEN** the case holds the conversation, the expected facts and no card data, and loads as an eval case

#### Scenario: Export as a document draft
- **WHEN** the specialist exports a corrected answer as a document
- **THEN** a Markdown draft with the question, the corrected answer, the cited sources and a review checklist is returned, and the knowledge base is unchanged

#### Scenario: No silent learning
- **WHEN** a correction is saved in one session
- **THEN** other sessions are unaffected until the reviewed document or rule is merged
