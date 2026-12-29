const source = {letterId: 1, number: 'HX-001', unitName: '测试公司', recipient: '测试客户', balance: 'CNY 70000.00', trigger: '未回函', returned: false}
let tasks = []
let reviews = []
export const ListConfirmationBatches = async () => [{id: 1, name:'测试批次', cutoff:'2026-12-31', lockedAt:'2027-01-01'}]
export const ListConfirmationAlternativeSources = async () => ({records:[source],hasMore:false})
export const ListConfirmationAlternativeTasks = async () => ({records:tasks.slice(),hasMore:false})
export const ListConfirmationAlternativeReviews = async () => reviews.slice()
export const CreateConfirmationAlternative = async (_, __, input) => {
 tasks.push({id: 1,...source,...input, currency:'CNY', amount:'70000.00', covered:'0.00', uncovered:'70000.00',status:'待负责人评估',updatedAt:'v1'})
 return 1
}
export const AddConfirmationAlternativeReview = async (_, __, ___, reviewer, conclusion, evidence) => {
 reviews.push({id:1,reviewer,conclusion,evidence,createdAt:'2027-03-01T12:00:00Z'})
 tasks[0].status='已评估 · 仍须回函'
}
