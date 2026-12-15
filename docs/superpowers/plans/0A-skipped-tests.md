# 0A: tests skipped as off screen

Task 2 of the shell workstream took the tab bar, the top bar, Home, the docked panel and the rail off the screen and out of key and mouse routing, leaving their code for 1C to reuse and 3J to delete. The tests below only exercise those surfaces, so each now starts with `offScreen(t, "<what>")` (internal/app/offscreen_test.go), which skips it. 3J finds them all with `grep -rn offScreen internal/app` and deletes them with the code.

Tests of behaviour that still exists (tab switching, next and previous, numbers, floats, the harness, the palette, copy mode, toasts, pop-ups) were updated for the new geometry instead.

193 tests in all, plus two rows of `TestContexts` (`panel open unfocused`, `panel focused`): the docked panel's contexts, which skip themselves the same way.

## The tab bar (84)

| Test | File |
|---|---|
| `TestReloadSettingsWidthResizes` | applysettings_test.go |
| `TestTabBarClickTabEndsBrowse` | browse_test.go |
| `TestTabBarNewTabInBrowsedProject` | browse_test.go |
| `TestTabBarServerMovesProjectWhileBrowsing` | browse_test.go |
| `TestGroupLabelStandsApartFromTheName` | claudebar_test.go |
| `TestLookClaudeRows` | claudebar_test.go |
| `TestSelectedFlaggedRowStillShowsTheCursor` | claudebar_test.go |
| `TestShellTabKeepsItsFolderRow` | claudebar_test.go |
| `TestTabIconsOffDropsTheEmoji` | claudebar_test.go |
| `TestWorkingTimeReadsFourMinutesAfterAClockStep` | claudebar_test.go |
| `TestTabBarCloseWithTheFloatShowingClosesTheTab` | float_test.go |
| `TestTabBarListsOwnersAndMarksTheirFloats` | float_test.go |
| `TestTabBarMode` | model_test.go |
| `TestTabBarRows` | model_test.go |
| `TestTabBarScrollsToSelection` | model_test.go |
| `TestTabBarStripListsItsKeys` | model_test.go |
| `TestMotionFlashLeavesAFlaggedRowPurple` | motion_test.go |
| `TestMotionFlashesARowThatJustFinished` | motion_test.go |
| `TestClickTabGoesToIt` | mouse_test.go |
| `TestClickWithoutMotionIsNotADrag` | mouse_test.go |
| `TestDragScrollsTheBar` | mouse_test.go |
| `TestDragTabReorders` | mouse_test.go |
| `TestOfferMidPressEndsTheDrag` | mouse_test.go |
| `TestStaleDragEndsOnTheNextPress` | mouse_test.go |
| `TestFoundMarksInTheTabBar` | offer_test.go |
| `TestBadgeGolden` | plugins_test.go |
| `TestBarKeyRunsOnHighlighted` | plugins_test.go |
| `TestBarKeyShortLabel` | plugins_test.go |
| `TestBarKeyWhenMine` | plugins_test.go |
| `TestPluginDirectKeyInTheTabBarKeepsItsWhen` | plugins_test.go |
| `TestPluginDirectKeyLeavesTabBarMovementAlone` | plugins_test.go |
| `TestMoveTabSendsMoveMessage` | projectpicker_test.go |
| `TestFullBarTabsHaveARepoColouredEdge` | rail_test.go |
| `TestTabBarWidthSetting` | rail_test.go |
| `TestZoomLeavesNoBarAndRestoresWhichWasShowing` | rail_test.go |
| `TestBarMarksStaleTabs` | reload_test.go |
| `TestBarSectionHeadingClickDoesNothing` | tabbar_test.go |
| `TestBarSectionsDrawn` | tabbar_test.go |
| `TestBarSectionsKeys` | tabbar_test.go |
| `TestBarSectionsScroll` | tabbar_test.go |
| `TestClickBackGoesOut` | tabbar_test.go |
| `TestClickBackInTabBar` | tabbar_test.go |
| `TestClickProjectRowGoesIn` | tabbar_test.go |
| `TestSelectedRowMarker` | tabbar_test.go |
| `TestTabBarArchivedProjectNoRow` | tabbar_test.go |
| `TestTabBarBackRowIgnoresTabKeys` | tabbar_test.go |
| `TestTabBarBackRowInProject` | tabbar_test.go |
| `TestTabBarBoldFollowsHighlight` | tabbar_test.go |
| `TestTabBarBrowseKeepsFocusWhenFocusedTabCloses` | tabbar_test.go |
| `TestTabBarBrowsedProjectArchived` | tabbar_test.go |
| `TestTabBarBrowsedTabGoesThere` | tabbar_test.go |
| `TestTabBarBrowsedTabsChange` | tabbar_test.go |
| `TestTabBarDigitWhileBrowsing` | tabbar_test.go |
| `TestTabBarDragReleasedOnProjectRowCancels` | tabbar_test.go |
| `TestTabBarDrawsLabelBeforeBadges` | tabbar_test.go |
| `TestTabBarDropsOnlyAmongSiblings` | tabbar_test.go |
| `TestTabBarEnterOnBackGoesOut` | tabbar_test.go |
| `TestTabBarEnterProjectRow` | tabbar_test.go |
| `TestTabBarEscEndsBrowse` | tabbar_test.go |
| `TestTabBarFolded` | tabbar_test.go |
| `TestTabBarFollowsTheWindowsProject` | tabbar_test.go |
| `TestTabBarForumPinnedFirst` | tabbar_test.go |
| `TestTabBarHLIgnoredWithVimOffButQLeaves` | tabbar_test.go |
| `TestTabBarHasNoTitleRowAndTabNumbersAlign` | tabbar_test.go |
| `TestTabBarHintsOnRowsThatArentTabs` | tabbar_test.go |
| `TestTabBarIndentLeavesRoomForTheName` | tabbar_test.go |
| `TestTabBarMovesAmongSiblings` | tabbar_test.go |
| `TestTabBarMovingIntoAFoldUnfoldsIt` | tabbar_test.go |
| `TestTabBarOrphanAtRoot` | tabbar_test.go |
| `TestTabBarProjectNameLinesUpWithFoldArrows` | tabbar_test.go |
| `TestTabBarProjectRowIgnoresTabKeys` | tabbar_test.go |
| `TestTabBarProjectRowPurple` | tabbar_test.go |
| `TestTabBarProjectTree` | tabbar_test.go |
| `TestTabBarQLeavesAndHLMoveWithVim` | tabbar_test.go |
| `TestTabBarScrollsToProjectRow` | tabbar_test.go |
| `TestTabBarSelectedRowsUseTheSelectedColour` | tabbar_test.go |
| `TestTabBarStepCrossesProjectRows` | tabbar_test.go |
| `TestTabBarTopLevel` | tabbar_test.go |
| `TestTopLevelOnlyLooseTabsNumbered` | tabbar_test.go |
| `TestTabPopupFollowsHighlight` | tabpopup_test.go |
| `TestTabPopupStaysOnScreen` | tabpopup_test.go |
| `TestTabBarEnterOnBack` | walk_test.go |
| `TestTabBarProjectRowsAreStops` | walk_test.go |
| `TestTabBarWalkKeysMoveHighlight` | walk_test.go |

## Home (41)

| Test | File |
|---|---|
| `TestHomeArchiveAsksFirst` | home_test.go |
| `TestHomeByRepoDragOntoProject` | home_test.go |
| `TestHomeByRepoEnterRepoFolds` | home_test.go |
| `TestHomeByRepoFolderLabel` | home_test.go |
| `TestHomeByRepoGolden` | home_test.go |
| `TestHomeByRepoHighlightFollowsTab` | home_test.go |
| `TestHomeByRepoNoTabs` | home_test.go |
| `TestHomeByRepoNumbers` | home_test.go |
| `TestHomeByRepoProjectInTwoRepos` | home_test.go |
| `TestHomeByRepoSameBaseName` | home_test.go |
| `TestHomeByRepoStrip` | home_test.go |
| `TestHomeByRepoSubSession` | home_test.go |
| `TestHomeByRepoTopLevelDetails` | home_test.go |
| `TestHomeByRepoTree` | home_test.go |
| `TestHomeByRepoUnknownRepo` | home_test.go |
| `TestHomeClickFoldArrow` | home_test.go |
| `TestHomeClickProjectGoesIn` | home_test.go |
| `TestHomeClickTabGoes` | home_test.go |
| `TestHomeDigitGoes` | home_test.go |
| `TestHomeDragStillMoves` | home_test.go |
| `TestHomeEnterSwitchesProject` | home_test.go |
| `TestHomeForumRowShowsLatestPosts` | home_test.go |
| `TestHomeGoBackByRepo` | home_test.go |
| `TestHomeNewProjectSendsMessage` | home_test.go |
| `TestHomeNumbers` | home_test.go |
| `TestHomeOpenPR` | home_test.go |
| `TestHomeOpenSelectsFocusedByRepo` | home_test.go |
| `TestHomeRKeepsTab` | home_test.go |
| `TestHomeRToggles` | home_test.go |
| `TestHomeSearch` | home_test.go |
| `TestHomeSelectedNotPurple` | home_test.go |
| `TestHomeStripKeepsEsc` | home_test.go |
| `TestHomeTopLevelCountsPurple` | home_test.go |
| `TestHomeTreeGolden` | home_test.go |
| `TestHomeWheel` | home_test.go |
| `TestNewWindowOpensHomeUnlessNeeded` | home_test.go |
| `TestShowSaysCovered` | home_test.go |
| `TestDragTabOntoProjectOnHome` | projectpicker_test.go |
| `TestMoveTabOnHome` | projectpicker_test.go |
| `TestPickerSwitchesFromHome` | projectpicker_test.go |
| `TestHomeWalkKeysMoveHighlight` | walk_test.go |

## The rail (24)

| Test | File |
|---|---|
| `TestLookClaudeRail` | claudebar_test.go |
| `TestLookRail` | look_test.go |
| `TestMotionFlashesARailRowThatJustFinished` | motion_test.go |
| `TestMotionOffRailResizesAtOnce` | motion_test.go |
| `TestMotionRailSlideResizesOnceAtTheEnd` | motion_test.go |
| `TestMotionShrinkingBarLeavesNoHole` | motion_test.go |
| `TestClickDuringTheSlideIsIgnored` | mouse_test.go |
| `TestClickTabGoesToItInTheRail` | mouse_test.go |
| `TestDragTabReordersInTheRail` | mouse_test.go |
| `TestRailBadgeGolden` | plugins_test.go |
| `TestNarrowWindowsGetARailOrNothing` | rail_test.go |
| `TestRailBackRow` | rail_test.go |
| `TestRailChoiceStaysThroughResizes` | rail_test.go |
| `TestRailDrawsARuleOnlyBetweenRepos` | rail_test.go |
| `TestRailHighlightsTheFocusedTab` | rail_test.go |
| `TestRailIsFourColumnsWithOneSymbolPerTab` | rail_test.go |
| `TestRailProjectRowColours` | rail_test.go |
| `TestRailProjectRows` | rail_test.go |
| `TestRailScrollsToProjectRow` | rail_test.go |
| `TestRailScrollsToTheSelection` | rail_test.go |
| `TestRailMarksStaleTabs` | reload_test.go |
| `TestRailSectionsBreakOnly` | tabbar_test.go |
| `TestRailShowsTree` | tabbar_test.go |
| `TestTabPopupBesideTheRail` | tabpopup_test.go |

## The docked panel (17)

| Test | File |
|---|---|
| `TestClickFocusesPanel` | dock_test.go |
| `TestDockPanel` | dock_test.go |
| `TestDockReplaces` | dock_test.go |
| `TestDockedPanelRemembered` | dock_test.go |
| `TestFocusThePanelWithOneDocked` | dock_test.go |
| `TestPanelGone` | dock_test.go |
| `TestPluginShowsPanelAfterUndock` | dock_test.go |
| `TestPluginShowsPanelAfterUndockWithNoReply` | dock_test.go |
| `TestServerDocksAndFocuses` | dock_test.go |
| `TestSwitchingTabsHandsTheKeysBack` | dock_test.go |
| `TestHelpActionInTheDockedPanel` | help_test.go |
| `TestHelpDock` | help_test.go |
| `TestHelpDockDuringARailSlide` | help_test.go |
| `TestHelpDockRemembered` | help_test.go |
| `TestHelpDockedMovesTheToastLeft` | help_test.go |
| `TestHelpTooNarrow` | help_test.go |
| `TestPanelCommandTogglesPanel` | plugins_test.go |

## The top bar (14)

| Test | File |
|---|---|
| `TestTopBarOnHidesAFloatThatNoLongerFits` | applysettings_test.go |
| `TestTabBarTopBarClickEndsBrowse` | browse_test.go |
| `TestTabHistoryAndTheTopBar` | tabhistory_test.go |
| `TestTopBarBreadcrumb` | topbar_test.go |
| `TestTopBarClicks` | topbar_test.go |
| `TestTopBarCountsNotificationsFromBeforeTheWindowStarted` | topbar_test.go |
| `TestTopBarGolden` | topbar_test.go |
| `TestTopBarHintNamesMainAgent` | topbar_test.go |
| `TestTopBarIconsOff` | topbar_test.go |
| `TestTopBarMovesTheCursorDown` | topbar_test.go |
| `TestTopBarNarrowCutsBreadcrumbFirst` | topbar_test.go |
| `TestTopBarPressEndsATabDrag` | topbar_test.go |
| `TestTopBarShowsNothingAtZero` | topbar_test.go |
| `TestTopBarTakesOneRow` | topbar_test.go |

## The tab bar's command box (5)

| Test | File |
|---|---|
| `TestCKeyShowsWholeCommand` | command_test.go |
| `TestCKeyWithNothingRunning` | command_test.go |
| `TestCKeyWithUnreadableCommand` | command_test.go |
| `TestCommandBoxClickOutsideCloses` | command_test.go |
| `TestPinsListCopiedRowGoesAfterCommandCopy` | pins_test.go |

## The tab bar's found list (5)

| Test | File |
|---|---|
| `TestClickFoundRowPicksIt` | mouse_test.go |
| `TestFoundEscAndOne` | offer_test.go |
| `TestFoundListsTwo` | offer_test.go |
| `TestFoundPickOfAWaitingOffer` | offer_test.go |
| `TestFoundZeroIsTheTenth` | offer_test.go |

## Docked help (1)

| Test | File |
|---|---|
| `TestLookHelpDocked` | look_test.go |

## The sliding rail (1)

| Test | File |
|---|---|
| `TestMotionSlidingBarIsAboveItsFill` | motion_test.go |

## The top bar's breadcrumb (1)

| Test | File |
|---|---|
| `TestBreadcrumbInStripWhenTopBarOff` | topbar_test.go |
