Feature: Disruptions
  A disruption is a declared fact that part of the network is expected to run
  late for a span of time. It changes no node or lane (ADR 0024).

  Background:
    Given the region "SP" is defined
    And an active "SORTATION_CENTER" node "sc" exists in the region "SP"

  Scenario: Declaring a disruption publishes DisruptionDeclared
    When I declare a "STRIKE" disruption over the region "SP" and the node "sc" delaying 1440 minutes
    Then the command succeeds
    And the last command published the event "DisruptionDeclared"
    And the node "sc" is ACTIVE
    And the disruption is "DECLARED" at revision 1

  Scenario: Revising and ending a disruption
    Given a "WEATHER" disruption over the region "SP" is declared
    When I revise the disruption to revision 2 delaying 60 minutes
    Then the command succeeds
    And the last command published the event "DisruptionRevised"
    And the disruption is "DECLARED" at revision 2
    When I end the disruption
    Then the command succeeds
    And the last command published the event "DisruptionEnded"
    And the disruption is "ENDED" at revision 3

  Scenario: An old revision number is refused
    Given a "WEATHER" disruption over the region "SP" is declared
    When I revise the disruption to revision 1 delaying 60 minutes
    Then the command is refused with "stale-disruption-revision"
    And nothing was stored by the last command

  Scenario: An ended disruption cannot be revised or ended again
    Given a "CLOSURE" disruption over the region "SP" is declared
    And the disruption has ended
    When I revise the disruption to revision 9 delaying 60 minutes
    Then the command is refused with "disruption-ended"
    And nothing was stored by the last command
    When I end the disruption
    Then the command is refused with "disruption-ended"
    And nothing was stored by the last command

  Scenario: An unknown node in the scope is refused
    When I declare a disruption over the unknown node "node-404"
    Then the command is refused with "unknown-scope-node"
    And nothing was stored by the last command

  Scenario: An unknown lane in the scope is refused
    When I declare a disruption over the unknown lane "lane-404"
    Then the command is refused with "unknown-scope-lane"
    And nothing was stored by the last command

  Scenario: An unknown region in the scope is refused
    When I declare a disruption over the unknown region "region-404"
    Then the command is refused with "unknown-region"
    And nothing was stored by the last command
