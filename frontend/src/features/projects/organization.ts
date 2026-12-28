import { companies, type EntityKind } from './overview'

export type { EntityKind } from './overview'

interface EntityDetails {
  parent: string | null
  region: string
  ownership: number | null
  included: boolean
  account: string | null
  method: '逐级汇总' | '全额合并' | '不纳入'
}

export type Entity = EntityDetails & { id?: number; code: string; name: string; type: EntityKind }

const details: Record<string, EntityDetails> = {
  HQ: { parent: null, region: '集团总部', ownership: null, included: true, account: 'HY-001', method: '逐级汇总' },
  EC: { parent: 'HQ', region: '华东', ownership: 100, included: true, account: 'HY-010', method: '逐级汇总' },
  SC: { parent: 'HQ', region: '华南', ownership: 80, included: true, account: 'HY-020', method: '逐级汇总' },
  SZ: { parent: 'SC', region: '华南', ownership: 90, included: true, account: 'HY-021', method: '全额合并' },
  CD: { parent: 'HQ', region: '西南', ownership: 75, included: true, account: null, method: '全额合并' },
  HZ: { parent: 'EC', region: '华东', ownership: 100, included: true, account: 'HY-011', method: '全额合并' },
  WH: { parent: 'HQ', region: '华中', ownership: 70, included: true, account: 'HY-031', method: '全额合并' },
  NJ: { parent: 'EC', region: '华东', ownership: 60, included: true, account: null, method: '全额合并' },
}

export const entities: Entity[] = [
  ...companies.map(company => ({
    code: company.code,
    name: company.name,
    type: company.type,
    ...details[company.code],
  })),
  { code: 'NB', name: '宁波远成贸易有限公司', type: '单体公司', parent: 'EC', region: '华东', ownership: 20, included: false, account: null, method: '不纳入' },
]

