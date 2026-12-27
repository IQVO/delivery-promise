Feature: The later days a delivery could move to
  customer-ordering offers a shopper a later day only when this read lists one
  (ADR 0037): a local day of the delivery station after the promised one, at
  most 7 days ahead, with a delivery wave that has room. It writes nothing.

  Background:
    Given the worked-example network is projected
    And delivery waves are scheduled on the days 24 to 31
    And I quote 2 of "ci-1001" for postal prefix "787"
    And a promise exists from the NEXT_DAY offer

  Scenario: A confirmed promise lists the later days of its station
    Given I confirm the promise for the order "ord-1" group 1
    When a GET request is sent to "/promises/{promiseId}/later-days"
    Then the response status is 200
    And the response list "days" has 6 items
    And the response field "days.0.deliveryDay" is "2026-10-24"
    And the response field "days.0.windowStart" is "2026-10-24T14:00:00Z"
    And the response field "days.0.windowEnd" is "2026-10-25T02:00:00Z"
    And the response field "days.0.timeZone" is "America/Chicago"
    And the response field "days.5.deliveryDay" is "2026-10-29"

  Scenario: A day whose only wave is cancelled is not listed
    Given I confirm the promise for the order "ord-1" group 1
    And the wave "W-DAU1-1024" is cancelled
    When a GET request is sent to "/promises/{promiseId}/later-days"
    Then the response list "days" has 5 items
    And the response field "days.0.deliveryDay" is "2026-10-25"

  Scenario: A promise that is not confirmed cannot move
    When a GET request is sent to "/promises/{promiseId}/later-days"
    Then the response status is 200
    And the response list "days" has 0 items

  Scenario: An unknown promise is not found
    When a GET request is sent to "/promises/prm-nope/later-days"
    Then the response status is 404
    And the response problem is "not-found"

  Scenario: An accepted change moves the window to that day
    Given I confirm the promise for the order "ord-1" group 1
    When the delivery change to "2026-10-26" is applied
    Then the promise is CONFIRMED
    And the promise has 1 revision with the reason "CUSTOMER_REQUESTED"
    And the last command published the event "PromiseRevised" 1 time
    When a GET request is sent to "/promises/{promiseId}/later-days"
    Then the response field "days.0.deliveryDay" is "2026-10-27"

  Scenario: A change to the promised day or earlier changes nothing
    Given I confirm the promise for the order "ord-1" group 1
    When the delivery change to "2026-10-23" is applied
    Then the last command published no events

  Scenario: A promise that is not confirmed is not rescheduled
    When the delivery change to "2026-10-26" is applied
    Then the promise is PROVISIONAL
    And the last command published no events
