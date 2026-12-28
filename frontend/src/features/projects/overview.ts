export type EntityKind = '集团主体' | '子集团' | '单体公司'
export type CompanyStatus = '已完成' | '处理中' | '待复核' | '未开始'

export interface Company {
  code: string
  name: string
  type: EntityKind
  status: CompanyStatus
  progress: number
  updated: string
}

export const companies: Company[] = [
  { code: 'HQ', name: '华远集团总部', type: '集团主体', status: '已完成', progress: 100, updated: '12月24日 14:32' },
  { code: 'EC', name: '华东运营子集团', type: '子集团', status: '处理中', progress: 72, updated: '12月24日 13:18' },
  { code: 'SC', name: '华南实业子集团', type: '子集团', status: '待复核', progress: 94, updated: '12月24日 11:46' },
  { code: 'SZ', name: '深圳华远科技有限公司', type: '单体公司', status: '已完成', progress: 100, updated: '12月23日 17:05' },
  { code: 'CD', name: '成都华远供应链有限公司', type: '单体公司', status: '未开始', progress: 0, updated: '—' },
  { code: 'HZ', name: '杭州远景商贸有限公司', type: '单体公司', status: '处理中', progress: 48, updated: '12月23日 15:21' },
  { code: 'WH', name: '武汉华远实业有限公司', type: '单体公司', status: '待复核', progress: 88, updated: '12月23日 14:12' },
  { code: 'NJ', name: '南京华远运营有限公司', type: '单体公司', status: '未开始', progress: 0, updated: '—' },
]

export const statuses: CompanyStatus[] = ['已完成', '处理中', '待复核', '未开始']

export const statusClass: Record<CompanyStatus, string> = {
  已完成: 'complete',
  处理中: 'processing',
  待复核: 'review',
  未开始: 'pending',
}
