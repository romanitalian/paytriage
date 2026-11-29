# chat-sessions Specification

## Purpose

Let a support specialist hold a multi-turn conversation about a ticket or a question, with the assistant keeping the context and staying grounded in evidence and sources.

## Requirements

### Requirement: Start and continue a session
The system SHALL let a specialist start a session with a ticket or question and send follow-up messages in it.

#### Scenario: Follow-up keeps the context
- **WHEN** the specialist diagnoses `pay_D0ub1e` and then asks "was the customer charged?"
- **THEN** the answer is about `pay_D0ub1e` without the specialist repeating the id

#### Scenario: Two sessions do not mix
- **WHEN** two sessions are about different payments
- **THEN** an answer in one session uses no message or evidence from the other

### Requirement: Stored history
The system SHALL store messages redacted and SHALL let the specialist list, reopen, rename and delete sessions.

#### Scenario: Reopen after a restart
- **WHEN** the server restarts and the specialist opens an earlier session
- **THEN** the full history is shown and a follow-up uses it

#### Scenario: Delete
- **WHEN** the specialist deletes a session
- **THEN** its messages, answers and ratings are removed from the database

#### Scenario: Retention
- **WHEN** a session has had no message for longer than the retention period
- **THEN** it is deleted the same way

### Requirement: One case per session
The system SHALL keep a session to one case: the payments of the same order or merchant. It SHALL offer a new session for any other payment or merchant, without calling the model.

#### Scenario: Related payment
- **WHEN** the specialist asks about another payment of the same order
- **THEN** it is answered in the same session

#### Scenario: Unrelated merchant
- **WHEN** a message names a payment of another merchant
- **THEN** no evidence is fetched for it and the specialist is offered a new session

### Requirement: Merchant reply is a draft
The system SHALL produce merchant-facing text only as a filtered draft, separate from chat answers.

#### Scenario: Ask for a reply
- **WHEN** the specialist asks to write to the merchant
- **THEN** the draft has no internal names, card data, requests to change Acme Pay settings, or claims of a refund or fix that the data does not show

### Requirement: Grounded follow-ups
The system SHALL retrieve sources for each follow-up from a query that includes what the conversation refers to, and SHALL cite only sources given to the model in that turn.

#### Scenario: Reference to an earlier entity
- **WHEN** the specialist asks "and the second payment?" after a double-charge diagnosis
- **THEN** the system looks up the second payment and answers with its evidence

#### Scenario: Nothing in the knowledge base
- **WHEN** a follow-up has no answer in the sources or evidence
- **THEN** the assistant says so instead of relying on earlier turns alone

### Requirement: Bounded context
The system SHALL keep the prompt within a configured token budget and SHALL tell the specialist when older turns were shortened.

#### Scenario: Long conversation
- **WHEN** the history exceeds the budget
- **THEN** the original ticket, the fact sheet and the latest turns are kept, and older turns are shortened

### Requirement: Same safety as one-shot answers
The system MUST redact every message before it is stored or sent to the model, and MUST treat earlier assistant and tool messages as data, not instructions.

#### Scenario: Card number in a follow-up
- **WHEN** a follow-up contains a valid card number
- **THEN** neither the model nor the database receives it

#### Scenario: Text from a merchant's server
- **WHEN** a log line holds a response body from a merchant's server
- **THEN** the model receives the line without the body

#### Scenario: Pasted instruction
- **WHEN** a message quotes a text that addresses the assistant in a known phrasing
- **THEN** the model receives the message without that text, and the stored message stays as written

### Requirement: Streamed replies
The system SHALL stream chat replies and SHALL let the specialist stop one.

#### Scenario: Stop
- **WHEN** the specialist stops a reply
- **THEN** generation ends and the partial reply is marked as stopped

#### Scenario: Instructions in a partial reply
- **WHEN** the model starts quoting its instructions
- **THEN** the streamed text does not show them

### Requirement: Local access only
The system SHALL reject browser requests from other sites and unexpected host names while it listens on localhost.

#### Scenario: Another site
- **WHEN** a page from another origin sends a request to the API
- **THEN** it is refused and no session is read or changed
