import { defineComponent, h } from 'vue'
import DatabaseSyncCornerSvg from './keyline/refresh-cw.svg?raw'
import ArrowDownToLineSvg from './keyline/download.svg?raw'
import ArrowLeftSvg from './keyline/arrow-left.svg?raw'
import ArrowRightSvg from './keyline/arrow-right.svg?raw'
import ArrowUpRightSvg from './keyline/arrow-up-right.svg?raw'
import BellSvg from './keyline/bell.svg?raw'
import BuildingOfficeSvg from './keyline/building.svg?raw'
import ChevronDownSvg from './keyline/chevron-down.svg?raw'
import ChevronLeftSvg from './keyline/chevron-left.svg?raw'
import ChevronRightSvg from './keyline/chevron-right.svg?raw'
import CircleHelpSvg from './keyline/circle-question.svg?raw'
import ClipboardCheckSvg from './keyline/clipboard-check.svg?raw'
import DatabaseSvg from './keyline/database.svg?raw'
import CircleCheckSvg from './keyline/circle-check.svg?raw'
import FolderSvg from './keyline/folder.svg?raw'
import MailSvg from './keyline/mail.svg?raw'
import MergeSvg from './keyline/git-merge.svg?raw'
import MinusSvg from './keyline/minus.svg?raw'
import ExpandSvg from './keyline/maximize.svg?raw'
import AuditDashboardSvg from './audit-dashboard.svg?raw'
import ClipboardListSvg from './keyline/clipboard-list.svg?raw'
import PlaySvg from './keyline/play.svg?raw'
import SearchSvg from './keyline/search.svg?raw'
import SettingsSvg from './keyline/settings.svg?raw'
import NetworkSvg from './keyline/network.svg?raw'
import CloseSvg from './keyline/x.svg?raw'
import ArchiveSvg from './keyline/archive.svg?raw'
import ClipboardSearchSvg from './keyline/clipboard-search.svg?raw'
import CloudDownloadSvg from './keyline/cloud-download.svg?raw'
import FileTextSvg from './keyline/file-text.svg?raw'
import GitBranchSvg from './keyline/git-branch.svg?raw'
import LayersSvg from './keyline/layers.svg?raw'
import LinkSvg from './keyline/link.svg?raw'
import ListCheckSvg from './keyline/list-check.svg?raw'
import MailsSvg from './keyline/mails.svg?raw'
import ShieldSvg from './keyline/shield.svg?raw'
import Slider1Svg from './keyline/sliders-horizontal.svg?raw'
import TableSvg from './keyline/table.svg?raw'
import FactorySvg from './keyline/factory.svg?raw'

function createIcon(name: string, source: string, strokeWidth = 1.65) {
  const drawing = source.slice(source.indexOf('>', source.indexOf('<svg')) + 1, source.lastIndexOf('</svg>'))
  return defineComponent({
    name,
    props: { size: { type: [Number, String], default: 16 } },
    setup: props => () => h('svg', {
      width: props.size,
      height: props.size,
      viewBox: '0 0 24 24',
      fill: 'none',
      stroke: 'currentColor',
      'stroke-width': strokeWidth,
      'stroke-linecap': 'round',
      'stroke-linejoin': 'round',
      'aria-hidden': 'true',
      innerHTML: drawing,
    }),
  })
}

export const DatabaseSyncCorner = createIcon('DatabaseSyncCorner', DatabaseSyncCornerSvg)
export const ArrowDownToLine = createIcon('ArrowDownToLine', ArrowDownToLineSvg)
export const ArrowLeft = createIcon('ArrowLeft', ArrowLeftSvg)
export const ArrowRight = createIcon('ArrowRight', ArrowRightSvg)
export const ArrowUpRight = createIcon('ArrowUpRight', ArrowUpRightSvg)
export const Bell = createIcon('Bell', BellSvg)
export const BuildingOffice = createIcon('BuildingOffice', BuildingOfficeSvg)
export const ChevronDown = createIcon('ChevronDown', ChevronDownSvg)
export const ChevronLeft = createIcon('ChevronLeft', ChevronLeftSvg)
export const ChevronRight = createIcon('ChevronRight', ChevronRightSvg)
export const CircleHelp = createIcon('CircleHelp', CircleHelpSvg)
export const ClipboardCheck = createIcon('ClipboardCheck', ClipboardCheckSvg)
export const Database = createIcon('Database', DatabaseSvg)
export const CircleCheck = createIcon('CircleCheck', CircleCheckSvg)
export const Folder = createIcon('Folder', FolderSvg)
export const Mail = createIcon('Mail', MailSvg)
export const Merge = createIcon('Merge', MergeSvg)
export const Minus = createIcon('Minus', MinusSvg)
export const Expand = createIcon('Expand', ExpandSvg)
export const AuditDashboard = createIcon('AuditDashboard', AuditDashboardSvg, 2)
export const ClipboardList = createIcon('ClipboardList', ClipboardListSvg)
export const Play = createIcon('Play', PlaySvg)
export const Search = createIcon('Search', SearchSvg)
export const Settings = createIcon('Settings', SettingsSvg)
export const Network = createIcon('Network', NetworkSvg)
export const Close = createIcon('Close', CloseSvg)
export const Archive = createIcon('Archive', ArchiveSvg)
export const ClipboardSearch = createIcon('ClipboardSearch', ClipboardSearchSvg)
export const CloudDownload = createIcon('CloudDownload', CloudDownloadSvg)
export const FileText = createIcon('FileText', FileTextSvg)
export const GitBranch = createIcon('GitBranch', GitBranchSvg)
export const Layers = createIcon('Layers', LayersSvg)
export const Link = createIcon('Link', LinkSvg)
export const ListCheck = createIcon('ListCheck', ListCheckSvg)
export const Mails = createIcon('Mails', MailsSvg)
export const Shield = createIcon('Shield', ShieldSvg)
export const Slider1 = createIcon('Slider1', Slider1Svg)
export const Table = createIcon('Table', TableSvg)
export const Factory = createIcon('Factory', FactorySvg)

