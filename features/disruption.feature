Feature: Declared disruptions delay quotes and flag promises
  node-topology declares that part of the network is expected to run late for a
  span of time. When the promise policy applies disruptions, a path that uses it
  is quoted later without a confidence, a confirmed promise that would miss its
  window is AT_RISK with the reason DISRUPTION and held, and the risk is cleared
  when the window is reachable again (ADR 0038). Off by default.

  Background:
    Given the worked-example network is projected
    And the delivery wave of the day after is scheduled

  Scenario: Legacy unchanged - with disruptions off, a declared disruption changes nothing
    Given I quote 2 of "ci-1001" for postal prefix "787" on the tier NEXT_DAY
    And the quote is remembered
    And a disruption "d-1" delays the lane "lane-2" by 720 minutes
    When I quote 2 of "ci-1001" for postal prefix "787" on the tier NEXT_DAY
    Then the quote is the remembered one
    Given a promise exists from the NEXT_DAY offer
    And I confirm the promise for the order "ord-1" group 1
    When the disruptions are swept
    Then the promise is CONFIRMED
    And the last command published no events

  Scenario: A disrupted lane delays the quote
    Given the policy applies disruptions
    And a disruption "d-1" delays the lane "lane-2" by 720 minutes
    When I quote 2 of "ci-1001" for postal prefix "787" on the tier TWO_DAY
    Then the TWO_DAY offer promises delivery between "2026-10-24T09:00:00-05:00" and "2026-10-24T21:00:00-05:00"
    And the TWO_DAY offer carries no confidence

  Scenario: A region disruption delays the paths through its member nodes once
    Given the policy applies disruptions
    And a disruption "d-1" delays the region "R-SC" by 720 minutes
    When I quote 2 of "ci-1001" for postal prefix "787" on the tier TWO_DAY
    Then the TWO_DAY offer promises delivery between "2026-10-24T09:00:00-05:00" and "2026-10-24T21:00:00-05:00"

  Scenario: A lane the path does not use, or uses outside the span, delays nothing
    Given the policy applies disruptions
    And a disruption "d-1" delays the lane "lane-99" by 720 minutes
    And a disruption "d-2" delays the lane "lane-2" by 720 minutes starting in 72 hours
    When I quote 2 of "ci-1001" for postal prefix "787" on the tier NEXT_DAY
    Then the NEXT_DAY offer promises delivery between "2026-10-23T09:00:00-05:00" and "2026-10-23T21:00:00-05:00"

  Scenario: A promise that would miss is at risk, held, and cleared by the ending
    Given the policy applies disruptions
    And a confirmed NEXT_DAY promise
    And a disruption "d-1" delays the lane "lane-2" by 720 minutes
    When the disruptions are swept
    Then the promise is AT_RISK
    And the promise is at risk for "DISRUPTION"
    And the last command published the event "PromiseAtRisk" 1 time
    When the sweeper re-promises the at-risk promises
    Then the promise is AT_RISK
    And the last command published no events
    Given the disruption "d-1" ends
    When the disruptions are swept
    Then the promise is CONFIRMED
    And the last command published the event "PromiseRiskCleared" 1 time

  Scenario: A promise with slack is not flagged
    Given the policy applies disruptions
    And a confirmed NEXT_DAY promise
    And a disruption "d-1" delays the lane "lane-2" by 60 minutes
    When the disruptions are swept
    Then the promise is CONFIRMED
    And the last command published no events

  Scenario: A revision clears the risk and a later one raises it again
    Given the policy applies disruptions
    And a confirmed NEXT_DAY promise
    And a disruption "d-1" delays the lane "lane-2" by 720 minutes
    And the disruptions are swept
    And the disruption "d-1" is revised at revision 2 to 60 minutes
    When the disruptions are swept
    Then the promise is CONFIRMED
    Given the disruption "d-1" is revised at revision 3 to 720 minutes
    When the disruptions are swept
    Then the promise is AT_RISK

  Scenario: A span that runs out is cleared by the sweep without any event
    Given the policy applies disruptions
    And a confirmed NEXT_DAY promise
    And a disruption "d-1" delays the lane "lane-1" by 720 minutes for 5 hours
    And the disruptions are swept
    And the clock advances 301 minutes
    When the disruptions are swept
    Then the promise is CONFIRMED
    And the last command published the event "PromiseRiskCleared" 1 time

  Scenario: A harder reason replaces the disruption risk
    Given the policy applies disruptions
    And a confirmed NEXT_DAY promise
    And a disruption "d-1" delays the lane "lane-2" by 720 minutes
    And the disruptions are swept
    When the departure "dep-SAU1-DAU1-2200" is cancelled
    Then the last command published the event "PromiseAtRisk" 1 time

  Scenario: Late and out-of-order disruption facts converge
    Given the policy applies disruptions
    And the disruption "d-1" ends
    And a disruption "d-1" delays the lane "lane-2" by 720 minutes
    When I quote 2 of "ci-1001" for postal prefix "787" on the tier NEXT_DAY
    Then the NEXT_DAY offer promises delivery between "2026-10-23T09:00:00-05:00" and "2026-10-23T21:00:00-05:00"
    Given the disruption "d-2" is revised at revision 3 to 720 minutes
    And the disruption "d-2" is revised at revision 2 to 60 minutes
    When I quote 2 of "ci-1001" for postal prefix "787" on the tier TWO_DAY
    Then the TWO_DAY offer promises delivery between "2026-10-24T09:00:00-05:00" and "2026-10-24T21:00:00-05:00"
