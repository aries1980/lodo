Feature: TUI edit validation controls Logseq writes
  Full-block edits are validated before the graph client writes them.

  Scenario: Valid edit saves through update_block
    Given a TODO "Write report" with duration "30m"
    When I save an edit changing duration to "45m"
    Then Logseq received one update_block
      And no calendar writes occur

  Scenario: Bad duration blocks the save
    Given a TODO "Write report" with duration "30m"
    When I save an edit with duration "banana"
    Then validation reports "bad-property-value"
      And no Logseq writes occur

  Scenario: Unknown time-map blocks, dropdown patch fixes
    Given a TODO "Write report" with duration "30m" and time-map "nope"
    When I save an edit with time-map "nope"
    Then validation reports "unknown-time-map"
      And no Logseq writes occur
    When I apply the time-map dropdown fix "deep-work"
    Then the edit validates
      And saving writes one update_block
