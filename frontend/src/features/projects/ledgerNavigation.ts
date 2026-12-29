import { ClipboardList, Database, ListCheck, Search } from '../../icons/keyline'

export const ledgerModuleLabel = '查账与抽凭'

export const ledgerGroups = {
  books: {
    id: 'books', label: '账簿查询', icon: Database,
    tabs: [
      { id: 'balances', label: '科目余额', icon: Database },
      { id: 'vouchers', label: '凭证明细', icon: ClipboardList },
      { id: 'search', label: '组合筛选', icon: Search },
    ],
  },
  sampling: {
    id: 'sampling', label: '抽凭检查', icon: ListCheck,
    tabs: [
      { id: 'samples', label: '大额抽凭', icon: ListCheck },
      { id: 'random', label: '随机选样', icon: ListCheck },
    ],
  },
  receivables: {
    id: 'receivables', label: '往来与账龄', icon: ClipboardList,
    tabs: [
      { id: 'counterparty', label: '往来明细', icon: ClipboardList },
      { id: 'settlement', label: '逐笔核销', icon: ListCheck },
      { id: 'carryover', label: '上年衔接', icon: ClipboardList },
      { id: 'aging', label: '账龄分段', icon: ListCheck },
    ],
  },
} as const

export const ledgerGroupItems = Object.values(ledgerGroups)

export type LedgerGroupId = keyof typeof ledgerGroups
export type LedgerTabId = (typeof ledgerGroups)[LedgerGroupId]['tabs'][number]['id']
export type LedgerEntryRequest = { tab: 'balances' | 'vouchers'; batchId: number }
