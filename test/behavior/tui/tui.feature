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
    Given a TODO "Write report" with duration "30m" and time-map "deep-work"
    When I save an edit with time-map "nope"
    Then validation reports "unknown-time-map"
      And no Logseq writes occur
    When I apply the time-map dropdown fix "deep-work"
    Then the edit validates
      And saving writes one update_block

  Scenario: Cancelling an invalid edit returns to the task list
    Given a TODO "Write report" with duration "30m"
    When I save an edit with duration "banana"
    Then validation reports "bad-property-value"
    When I press "esc" in the TUI
    Then the TUI is on the task list
      And no Logseq writes occur

  Scenario: Unknown property stays advisory and saves
    Given a TODO "Write report" with duration "30m"
    When I edit the task in the TUI with:
      """
      TODO Write report
      duration:: 45m
      custom:: keep me
      """
    Then the TUI shows "saved."
      And Logseq received one update_block
      And the saved block contains "custom:: keep me"

  Scenario: Completing a task confirms then writes DONE
    Given a TODO "Write report" with duration "30m"
    When I press "c" in the TUI
    Then the TUI shows "Complete task — confirmation"
    When I press "n" in the TUI
    Then the TUI is on the task list
      And no Logseq writes occur
    When I press "c" in the TUI
      And I press "y" in the TUI
    Then Logseq received one update_block
      And the saved block starts with "DONE "
      And the TUI shows "Completed"
      And the TUI shows an empty task list

  Scenario: Deleting a task confirms then removes it
    Given a TODO "Write report" with duration "30m"
    When I press "d" in the TUI
    Then the TUI shows "Delete task — confirmation"
    When I press "esc" in the TUI
    Then the TUI is on the task list
      And no Logseq writes occur
    When I press "d" in the TUI
      And I press "y" in the TUI
    Then Logseq received one remove_block
      And the TUI shows "Deleted"
      And the TUI shows an empty task list

  Scenario: New task through the TUI appends to the page
    Given a TODO "Write report" with duration "30m"
    When I press "n" in the TUI
      And the editor returns:
      """
      TODO Draft memo
      duration:: 20m
      # lodo-tui: hint line
      """
      And I press "enter" in the TUI
    Then Logseq received one append_block
      And the appended block contains "TODO Draft memo"
      And the appended block does not contain "lodo-tui:"
      And the TUI shows "Draft memo"

  Scenario: Stale remote edit shows conflict and blocks the write
    Given a TODO "Write report" with duration "30m"
    When the remote task changes to duration "60m"
      And I save an edit changing duration to "45m"
    Then the TUI shows "Remote content changed"
      And no Logseq writes occur
    When I press "r" in the TUI
    Then the TUI shows "reloaded."
    When I press "enter" in the TUI
    Then the TUI shows "duration:: 60m"

  Scenario: Durationless TODO is corrected explicitly from the Issues screen
    Given a durationless TODO "Book train"
    When I press "i" in the TUI
    Then the TUI shows "Book train"
    When the editor returns:
      """
      TODO Book train
      duration:: 30m
      """
      And I press "e" in the TUI
    Then Logseq received one update_block
      And the saved block contains "duration:: 30m"
      And the TUI shows "0 issues"
      And the TUI shows "No graph issues."
      And no calendar writes occur
