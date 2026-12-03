import { focusedTab, orderedTabs, type PanelLayout, type PanelTab } from '../../lib/panelLayout'
import { windowIdOf } from '../../lib/windowTabs'
import { useApplets } from '../../stores/useApplets'
import { viewOfTab } from '../terminal/panelViews'

/** A tab a sidebar lists under its session or chat. */
export interface SessionTabRowItem {
  panel: string
  tab: PanelTab
}

/** The views a layout holds, in tab order. Window tabs are left out: each sidebar draws its windows its own way. */
export function viewTabRows(layout: PanelLayout): SessionTabRowItem[] {
  return orderedTabs(layout).filter(({ tab }) => !windowIdOf(tab))
}

/** A tab row is active when its session is the one on screen and the tab is in front there. */
export function isTabRowActive(onScreen: boolean, layout: PanelLayout, tabId: string): boolean {
  return onScreen && focusedTab(layout) === tabId
}

export function useSessionTabLabel(): (tab: PanelTab) => string {
  const applets = useApplets()
  return (tab) => applets.tabTitle(tab) ?? viewOfTab(tab)?.label ?? tab.id
}
