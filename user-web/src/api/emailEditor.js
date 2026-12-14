import { http } from '@/utils/request'

export const sendEditorTest = message => http.post('/api/email/test-send', message)
