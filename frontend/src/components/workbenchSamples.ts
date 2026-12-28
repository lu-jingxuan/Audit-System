import type { Component } from 'vue'
import {
  Archive,
  ClipboardCheck,
  ClipboardList,
  ClipboardSearch,
  CloudDownload,
  Database,
  FileText,
  GitBranch,
  Layers,
  Link,
  ListCheck,
  Mails,
  Shield,
  Slider1,
  Table,
} from '../icons/keyline'

export interface WorkbenchRecord {
  name: string
  code: string
  scope: string
  status: string
  details: [label: string, value: string][]
}

export interface WorkbenchModule {
  label: string
  views: { label: string; icon: Component; records: WorkbenchRecord[] }[]
}

// These examples only populate the UI while the Go services are being connected.
export const workbenchModules: WorkbenchModule[] = [
  {
    label: '集团取数',
    views: [
      {
        label: '数据源及账套', icon: Database,
        records: [
          { name: '华远集团财务库', code: 'DS-001', scope: '集团总部', status: '已连接', details: [['连接方式', '授权只读连接'], ['账套数量', '3 套']] },
          { name: '华南子集团账套备份', code: 'DS-002', scope: '华南实业子集团', status: '待导入', details: [['连接方式', '备份恢复后读取'], ['账套数量', '2 套']] },
        ],
      },
      {
        label: '批量取数任务', icon: CloudDownload,
        records: [
          { name: '集团总账批量取数', code: 'IMP-001', scope: '集团及下属公司', status: '进行中', details: [['取数内容', '总账、凭证和辅助核算'], ['公司进度', '6 / 8']] },
          { name: '华东子集团凭证明细', code: 'IMP-002', scope: '华东运营子集团', status: '已完成', details: [['取数内容', '凭证及分录明细'], ['公司进度', '3 / 3']] },
        ],
      },
      {
        label: '数据完整性检查', icon: ClipboardCheck,
        records: [
          { name: '期初及期末余额勾稽', code: 'CHK-001', scope: '集团总部', status: '已通过', details: [['校验对象', '科目余额与发生额'], ['结果', '余额勾稽一致']] },
          { name: '往来辅助核算覆盖', code: 'CHK-002', scope: '华南实业子集团', status: '待复核', details: [['校验对象', '客户及供应商辅助核算'], ['结果', '2 条记录需核实']] },
        ],
      },
    ],
  },
  {
    label: '查账与抽凭',
    views: [
      {
        label: '科目余额', icon: Table,
        records: [
          { name: '应收账款', code: 'BAL-1122', scope: '集团总部', status: '可查阅', details: [['科目代码', '1122'], ['期末余额', '¥ 2,460,000.00']] },
          { name: '主营业务收入', code: 'BAL-6001', scope: '华南实业子集团', status: '可查阅', details: [['科目代码', '6001'], ['本期发生额', '¥ 8,720,000.00']] },
        ],
      },
      {
        label: '凭证明细', icon: FileText,
        records: [
          { name: '销售结算确认', code: 'V-0128', scope: '集团总部', status: '可查阅', details: [['凭证日期', '2025-12-18'], ['发生额', '¥ 126,800.00']] },
          { name: '银行支付供应商货款', code: 'V-0156', scope: '深圳华远科技有限公司', status: '可查阅', details: [['凭证日期', '2025-12-24'], ['发生额', '¥ 48,600.00']] },
        ],
      },
      {
        label: '抽凭清单', icon: ListCheck,
        records: [
          { name: '收入大额凭证抽查', code: 'SMP-001', scope: '集团总部', status: '进行中', details: [['抽样方式', '金额筛选'], ['样本数', '12 份']] },
          { name: '采购凭证随机抽查', code: 'SMP-002', scope: '华东运营子集团', status: '待复核', details: [['抽样方式', '随机抽样'], ['样本数', '8 份']] },
        ],
      },
    ],
  },
  {
    label: '审计程序',
    views: [
      {
        label: '风险评估', icon: Shield,
        records: [
          { name: '收入截止风险', code: 'RSK-001', scope: '集团总部', status: '待复核', details: [['相关认定', '截止'], ['拟执行程序', '检查跨期发货、开票与入账记录']] },
          { name: '往来款项减值风险', code: 'RSK-002', scope: '华东运营子集团', status: '进行中', details: [['相关认定', '计价和分摊'], ['拟执行程序', '复核账龄和期后回款']] },
        ],
      },
      {
        label: '控制测试', icon: ClipboardList,
        records: [
          { name: '采购审批权限检查', code: 'CTL-001', scope: '华南实业子集团', status: '已完成', details: [['关键控制', '订单按额度分级审批'], ['样本数', '10 份']] },
          { name: '月末结账复核检查', code: 'CTL-002', scope: '集团总部', status: '进行中', details: [['关键控制', '财务负责人复核结账清单'], ['样本数', '4 期']] },
        ],
      },
      {
        label: '审计调整', icon: Slider1,
        records: [
          { name: '应收款项减值调整', code: 'ADJ-001', scope: '华东运营子集团', status: '待复核', details: [['调整科目', '信用减值损失'], ['调整金额', '¥ 68,000.00']] },
          { name: '跨期收入重分类', code: 'ADJ-002', scope: '集团总部', status: '已完成', details: [['调整科目', '主营业务收入'], ['调整金额', '¥ 36,000.00']] },
        ],
      },
    ],
  },
  {
    label: '函证管理',
    views: [
      {
        label: '函证选样', icon: ListCheck,
        records: [
          { name: '银行账户函证选样', code: 'CFM-001', scope: '集团总部', status: '已完成', details: [['函证类型', '银行存款'], ['选取数量', '4 户']] },
          { name: '应收客户选样', code: 'CFM-002', scope: '华东运营子集团', status: '待复核', details: [['函证类型', '应收账款'], ['选取数量', '9 户']] },
        ],
      },
      {
        label: '收发跟踪', icon: Mails,
        records: [
          { name: '华远总部银行函证', code: 'LET-001', scope: '集团总部', status: '待回函', details: [['函证类别', '银行账户'], ['发送日期', '2025-12-29']] },
          { name: '深圳公司客户函证', code: 'LET-002', scope: '深圳华远科技有限公司', status: '已回函', details: [['函证类别', '往来款项'], ['回函日期', '2026-01-06']] },
        ],
      },
      {
        label: '替代测试', icon: ClipboardSearch,
        records: [
          { name: '华东客户期后收款检查', code: 'ALT-001', scope: '华东运营子集团', status: '进行中', details: [['测试依据', '期后银行流水及回款凭证'], ['剩余样本', '2 笔']] },
          { name: '深圳公司发货及签收检查', code: 'ALT-002', scope: '深圳华远科技有限公司', status: '待复核', details: [['测试依据', '发货单及签收单'], ['检查样本', '3 笔']] },
        ],
      },
    ],
  },
  {
    label: '内部交易与合并',
    views: [
      {
        label: '内部往来核对', icon: Link,
        records: [
          { name: '华东与集团总部往来核对', code: 'IC-001', scope: '华东运营子集团', status: '待复核', details: [['交易对手', '华远集团总部'], ['未调节差异', '¥ 18,000.00']] },
          { name: '华南与深圳内部购销', code: 'IC-002', scope: '华南实业子集团', status: '已完成', details: [['交易对手', '深圳华远科技有限公司'], ['未调节差异', '¥ 0.00']] },
        ],
      },
      {
        label: '抵销分录', icon: GitBranch,
        records: [
          { name: '内部债权债务抵销', code: 'ELM-001', scope: '最终集团', status: '待复核', details: [['抵销类型', '应收应付抵销'], ['分录金额', '¥ 320,000.00']] },
          { name: '子集团内部收入成本抵销', code: 'ELM-002', scope: '华南实业子集团', status: '已完成', details: [['抵销类型', '收入成本抵销'], ['分录金额', '¥ 165,000.00']] },
        ],
      },
      {
        label: '合并报表', icon: Layers,
        records: [
          { name: '华南子集团合并资产负债表', code: 'CON-001', scope: '华南实业子集团', status: '待复核', details: [['合并层级', '子集团'], ['报表版本', '草稿 V2']] },
          { name: '集团合并利润表', code: 'CON-002', scope: '最终集团', status: '进行中', details: [['合并层级', '最终集团'], ['报表版本', '草稿 V1']] },
        ],
      },
    ],
  },
  {
    label: '底稿与成果',
    views: [
      {
        label: 'Excel 底稿', icon: Table,
        records: [
          { name: '应收账款审定表', code: 'WP-001', scope: '华东运营子集团', status: '待复核', details: [['文件格式', 'Excel'], ['底稿索引', 'AR-01']] },
          { name: '货币资金审定表', code: 'WP-002', scope: '集团总部', status: '已完成', details: [['文件格式', 'Excel'], ['底稿索引', 'CA-01']] },
        ],
      },
      {
        label: '审计报告', icon: FileText,
        records: [
          { name: '集团审计报告草稿', code: 'REP-001', scope: '最终集团', status: '进行中', details: [['文件格式', 'Word'], ['成果版本', '草稿 V1']] },
          { name: '华南子集团审计总结', code: 'REP-002', scope: '华南实业子集团', status: '待复核', details: [['文件格式', 'Word'], ['成果版本', '草稿 V2']] },
        ],
      },
      {
        label: '归档成果', icon: Archive,
        records: [
          { name: '集团年度成果归档包', code: 'ARC-001', scope: '最终集团', status: '待归档', details: [['归档范围', '报表、底稿及审计报告'], ['文件数量', '0']] },
          { name: '华南子集团复核资料包', code: 'ARC-002', scope: '华南实业子集团', status: '已归档', details: [['归档范围', '合并报表及复核材料'], ['文件数量', '6']] },
        ],
      },
    ],
  },
]

