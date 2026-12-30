import { ElMessage } from 'element-plus'

const PREVIOUS_PAGE_MESSAGE_TYPES = ['error', 'warning']

export function closePreviousPageMessages(messageApi = ElMessage) {
  for (const type of PREVIOUS_PAGE_MESSAGE_TYPES) {
    messageApi.closeAll(type)
  }
}
