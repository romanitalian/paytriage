# diagnosis-structure Specification

## Purpose

Give the API and the screen a diagnosis in parts without paying a model to copy it.

## Requirements

### Requirement: Parts come from the answer
The system SHALL take the root cause, evidence and actions from the answer by code when it follows the format.

#### Scenario: Answer follows the format
- **WHEN** the answer has Cause, Evidence and What to do, once and in order
- **THEN** the parts hold the answer's own words and the model is asked only for the merchant reply

#### Scenario: Answer does not follow the format
- **WHEN** a part is missing, repeated, empty or out of order
- **THEN** the model structures the whole answer

### Requirement: Charges come from the data
The system MUST tell the merchant reply which payments took money from their status.

#### Scenario: Captured payment
- **WHEN** the payment is captured and the diagnosis does not say whether the customer was charged
- **THEN** the reply call receives the fact that the customer was charged

#### Scenario: No payment in the case
- **WHEN** the ticket names only a merchant
- **THEN** the reply call is told that charges are not known, and claims that nobody was charged are removed from the reply

### Requirement: Safe replies stay true
The system MUST NOT turn a sentence about the merchant's endpoint into a problem on Acme Pay's side, or a return to normal
into a refund.

#### Scenario: Latency returned to normal
- **WHEN** a reply says that latency has returned to normal
- **THEN** the sentence is kept
