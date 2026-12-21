<template>
  <div class="register-page">
    <el-card
      class="card"
      shadow="always"
    >
      <template #header>
        <div class="head">
          <h2>商户注册 / 开户</h2>
          <p class="sub">
            注册成功后即可开始使用；如需订阅功能模块，请在「功能模块市场」开通
          </p>
        </div>
      </template>

      <el-result
        v-if="cloudRegistrationOnly"
        icon="info"
        title="本部署的商户注册由云端统一受理"
        sub-title="请前往云端控制台注册/开户；注册完成后用邮件里的账号回到本页登录。"
      >
        <template #extra>
          <el-button
            type="primary"
            tag="a"
            :href="cloudUrl || 'https://work.xapptool.cn'"
            target="_blank"
            rel="noopener"
          >
            前往云端控制台
          </el-button>
          <el-button @click="$router.push('/login')">
            已有账号，去登录
          </el-button>
        </template>
      </el-result>

      <template v-if="!cloudRegistrationOnly">
        <el-steps
          :active="step"
          align-center
          finish-status="success"
          class="mb-16"
        >
          <el-step title="账户信息" />
          <el-step title="开户登记" />
          <el-step title="确认告知" />
        </el-steps>

        <el-form
          v-show="step === 0"
          ref="accountFormRef"
          :model="form"
          :rules="rules"
          :validate-on-rule-change="false"
          label-width="110px"
        >
          <el-form-item
            label="用户名"
            prop="username"
          >
            <el-input
              v-model="form.username"
              :placeholder="openingTenant ? '3-32 位字母数字下划线、点或短横线' : i18n.global.t('setup.adminUsernameHint')"
            />
          </el-form-item>
          <el-form-item
            label="密码"
            prop="password"
          >
            <el-input
              v-model="form.password"
              type="password"
              show-password
              autocomplete="new-password"
              :placeholder="openingTenant ? i18n.global.t('密码长度 8-64 位') : i18n.global.t('setup.adminPasswordHint2')"
            />
          </el-form-item>
          <el-form-item
            label="确认密码"
            prop="confirmPassword"
          >
            <el-input
              v-model="form.confirmPassword"
              type="password"
              show-password
              autocomplete="new-password"
              data-testid="register-confirm-password"
            />
          </el-form-item>
          <el-form-item
            label="登录邮箱"
            prop="email"
          >
            <el-input
              v-model="form.email"
              placeholder="用于登录与接收系统通知"
            />
          </el-form-item>
          <el-form-item
            v-if="tenantMode"
            label="租户代码"
            prop="tenant_code"
          >
            <el-input
              v-model="form.tenant_code"
              placeholder="加入已有商户时填写租户码；留空表示新商户开户"
            />
          </el-form-item>
        </el-form>

        <el-form
          v-show="step === 1"
          ref="registrationFormRef"
          :model="form"
          :rules="regRules"
          label-width="110px"
        >
          <el-alert
            type="info"
            :closable="false"
            class="mb-12"
            title="为什么需要这些信息"
            description="公司名称、负责人、联系电话、邮箱是平台履行监管责任时能够联系到经营主体的最小信息集。这些信息只用于合规登记与必要联系，不用于任何其它用途。"
          />
          <el-form-item
            label="公司名称"
            prop="company_name"
          >
            <el-input
              v-model="form.company_name"
              placeholder="营业执照上的名称（个人使用可填本人姓名）"
            />
          </el-form-item>
          <el-form-item
            label="负责人/法人"
            prop="real_name"
          >
            <el-input
              v-model="form.real_name"
              placeholder="负责人/法人姓名"
            />
          </el-form-item>
          <el-form-item
            label="联系电话"
            prop="phone"
          >
            <el-input
              v-model="form.phone"
              placeholder="中国大陆手机号，可加 +86 前缀"
            />
          </el-form-item>
          <el-form-item
            label="统一社会信用代码"
            prop="license_no"
          >
            <el-input
              v-model="form.license_no"
              maxlength="18"
              placeholder="选填，填写后须为 18 位数字或大写字母"
            />
          </el-form-item>
          <el-form-item
            label="通信地址"
            prop="address"
          >
            <el-input
              v-model="form.address"
              placeholder="必填，用于监管问询联系"
            />
          </el-form-item>
        </el-form>

        <div v-show="step === 2">
          <el-alert
            type="warning"
            show-icon
            :closable="false"
            title="平台监管责任告知"
            class="mb-12"
          />
          <div class="notice">
            {{ notice.notice || '加载中…' }}
          </div>
          <div class="notice-meta">
            协议版本 <span class="mono">{{ notice.agreement_version || '—' }}</span>
          </div>
          <el-checkbox
            v-model="form.regulatory_ack"
            class="mt-12"
          >
            我已阅读并同意上述告知，确认所填信息真实有效
          </el-checkbox>
        </div>

        <div class="actions">
          <el-button
            v-if="step > 0"
            @click="step--"
          >
            上一步
          </el-button>
          <el-button
            v-if="step < 2"
            type="primary"
            :loading="submitting"
            @click="next"
          >
            下一步
          </el-button>
          <el-button
            v-else
            type="primary"
            :loading="submitting"
            @click="submit"
          >
            完成注册
          </el-button>
          <el-button
            link
            type="primary"
            @click="$router.push('/login')"
          >
            已有账号，去登录
          </el-button>
        </div>
      </template>
    </el-card>
  </div>
</template>

<script setup>
import { ref, reactive, computed, onMounted } from 'vue'
import i18n from '@/i18n'
import { useRouter } from 'vue-router'
import { ElMessage, ElNotification } from 'element-plus'
import { http } from '@/utils/request'
import { regulatoryNotice } from '@/api/moduleMarket'
import { TenantApi } from '@/api/tenant'
import { useUserStore } from '@/stores/user'
import { usePermissionStore } from '@/stores/permission'

const router = useRouter()
const userStore = useUserStore()
const permissionStore = usePermissionStore()
const accountFormRef = ref()
const registrationFormRef = ref()
const step = ref(0)
const submitting = ref(false)
const notice = ref({ notice: '', agreement_version: '', required_fields: [] })

const form = reactive({
  username: '', password: '', confirmPassword: '', email: '',
  company_name: '', real_name: '', phone: '', license_no: '', address: '',
  regulatory_ack: false,
  tenant_code: ''
})

const tenantMode = ref(false)
const cloudRegistrationOnly = ref(false)
const cloudUrl = ref('')

const openingTenant = computed(() => tenantMode.value && !String(form.tenant_code || '').trim())

const rules = computed(() => ({
  username: [
    { required: true, message: '请输入用户名', trigger: 'blur' },
    {
      pattern: openingTenant.value ? /^[A-Za-z0-9_.-]{3,32}$/ : /^[A-Za-z0-9_]{3,20}$/,
      transform: value => openingTenant.value ? String(value || '').trim() : value,
      message: openingTenant.value
        ? '用户名必须为 3-32 位字母数字下划线、点或短横线'
        : i18n.global.t('setup.errUsernamePattern'),
      trigger: 'blur'
    }
  ],
  password: [
    { required: true, message: '请输入密码', trigger: 'blur' },
    {
      validator: (_rule, value, callback) => {
        const passwordBytes = new TextEncoder().encode(value).length
        const valid = openingTenant.value
          ? passwordBytes >= 8 && passwordBytes <= 64
          : passwordBytes >= 8 && /[a-z]/.test(value) && /[A-Z]/.test(value) && /[0-9]/.test(value)
        callback(valid ? undefined : new Error(i18n.global.t(openingTenant.value ? 'setup.errPasswordLen' : 'setup.adminPasswordHint')))
      },
      trigger: 'blur'
    }
  ],
  confirmPassword: [
    { required: true, message: '请再次输入密码', trigger: 'blur' },
    {
      validator: (r, v, cb) => (v === form.password ? cb() : cb(new Error('两次输入不一致'))),
      trigger: 'blur'
    }
  ],
  email: [
    { required: true, message: '请输入邮箱', trigger: 'blur' },
    {
      pattern: /^[A-Za-z0-9._%+-]+@[A-Za-z0-9.-]+\.[A-Za-z]{2,}$/,
      message: '邮箱格式不正确',
      trigger: 'blur'
    }
  ]
}))

const regRules = {
  company_name: [
    {
      validator: (_rule, value, callback) => {
        const normalized = String(value || '').trim()
        if (!normalized) return callback(new Error('请输入公司名称'))
        if (normalized.length < 2 || normalized.length > 100) return callback(new Error('名称长度需为 2-100 个字符'))
        return callback()
      },
      trigger: 'blur'
    }
  ],
  real_name: [
    {
      validator: (_rule, value, callback) => {
        const normalized = String(value || '').trim()
        if (!normalized) return callback(new Error('请输入负责人/法人姓名'))
        if (normalized.length < 2 || normalized.length > 32) return callback(new Error('姓名长度需为 2-32 个字符'))
        return callback()
      },
      trigger: 'blur'
    }
  ],
  phone: [
    {
      validator: (_rule, value, callback) => {
        const normalized = String(value || '').trim()
        if (!normalized) return callback(new Error('请输入手机号'))
        if (!/^(?:\+?86)?1[3-9]\d{9}$/.test(normalized)) return callback(new Error('手机号格式不正确（中国大陆手机号，兼容 +86）'))
        return callback()
      },
      trigger: 'blur'
    }
  ],
  license_no: [
    {
      validator: (_rule, value, callback) => {
        const normalized = String(value || '').trim()
        if (!normalized || /^[0-9A-HJ-NPQRTUWXY]{18}$/.test(normalized)) return callback()
        return callback(new Error('统一社会信用代码应为 18 位数字或大写字母（不含 I、O、S、V、Z）'))
      },
      trigger: 'blur'
    }
  ],
  address: [
    {
      validator: (_rule, value, callback) => {
        const normalized = String(value || '').trim()
        if (!normalized) return callback(new Error('请输入通信地址'))
        return callback()
      },
      trigger: 'blur'
    }
  ]
}

function normalizeAccountFields () {
  form.username = String(form.username || '').trim()
  form.email = String(form.email || '').trim()
  form.tenant_code = String(form.tenant_code || '').trim()
}

function normalizeRegistrationFields () {
  form.company_name = String(form.company_name || '').trim()
  form.real_name = String(form.real_name || '').trim()
  form.phone = String(form.phone || '').trim()
  form.license_no = String(form.license_no || '').trim()
  form.address = String(form.address || '').trim()
}

async function next () {
  if (step.value === 0) {
    normalizeAccountFields()
    const ok = await validateGroup(accountFormRef, ['username', 'password', 'confirmPassword', 'email'])
    if (!ok) return
  }
  if (step.value === 1) {
    normalizeRegistrationFields()
    const ok = await validateGroup(registrationFormRef, ['company_name', 'real_name', 'phone', 'license_no', 'address'])
    if (!ok) return
  }
  step.value++
}

async function validateGroup (formReference, fields) {
  try {
    return await formReference.value.validateField(fields)
  } catch {
    return false
  }
}

async function submit () {
  if (!form.regulatory_ack) {
    ElMessage.warning('请先阅读并确认平台监管责任告知')
    return
  }
  normalizeAccountFields()
  const accountValid = await validateGroup(accountFormRef, ['username', 'password', 'confirmPassword', 'email'])
  if (!accountValid) {
    step.value = 0
    return
  }
  normalizeRegistrationFields()
  const registrationValid = await validateGroup(registrationFormRef, ['company_name', 'real_name', 'phone', 'license_no', 'address'])
  if (!registrationValid) {
    step.value = 1
    return
  }

  submitting.value = true
  try {
    const tenantCode = String(form.tenant_code || '').trim()
    if (!tenantMode.value) {
      await submitSiteRegister()
    } else if (tenantCode) {
      await submitJoinTenant(tenantCode)
    } else {
      await submitOpenTenant()
    }
  } catch (e) {
    const bizCode = String(e?.bizCode ?? e?.response?.data?.code ?? '')
    const codeMsg = {
      4103: '该邮箱已注册，请直接登录或更换邮箱',
      4104: '平台当前已关闭注册，请联系管理员',
      4105: '注册过于频繁，请稍后再试',
      4106: '租户代码不存在，请向所属商户索取正确的租户代码'
    }
    ElMessage.error(codeMsg[bizCode] || e?.response?.data?.message || e?.message || '注册失败')
  } finally {
    submitting.value = false
  }
}

async function submitSiteRegister () {
  const res = await http.post('/api/auth/register', {
    username: form.username,
    password: form.password,
    email: form.email,
    phone: form.phone,
    real_name: form.real_name,
    company_name: form.company_name,
    license_no: form.license_no,
    address: form.address,
    regulatory_ack: form.regulatory_ack,
    agreement_version: notice.value.agreement_version
  })
  ElNotification({
    type: 'success',
    title: '注册成功！',
    message: '账号注册成功，已为您自动登录。',
    duration: 0
  })
  const token = res?.token || res?.data?.token || ''
  const user = res?.user || res?.data?.user || {}
  if (token) {
    userStore.login({
      ...user,
      username: user.username || form.username,
      email: user.email || form.email,
      role: user.role || 'user',
      tenant_id: res?.tenant_id ?? res?.data?.tenant_id ?? ''
    }, token)
    permissionStore.resetMenus()
    router.push('/')
  } else {
    router.push('/login')
  }
}

async function submitJoinTenant (tenantCode) {
  const res = await http.post('/api/auth/register', {
    username: form.username,
    password: form.password,
    email: form.email,
    phone: form.phone,
    real_name: form.real_name,
    tenant_code: tenantCode,
    company_name: form.company_name,
    license_no: form.license_no,
    address: form.address,
    regulatory_ack: form.regulatory_ack,
    agreement_version: notice.value.agreement_version
  })
  const joinedCode = res?.tenant_code || res?.data?.tenant_code || tenantCode
  ElNotification({
    type: 'success',
    title: '注册成功！',
    message: `已加入商户，租户代码：${joinedCode}。登录时请填写该租户代码（用户名或邮箱登录均可）。`,
    duration: 0
  })
  const token = res?.token || res?.data?.token || ''
  const user = res?.user || res?.data?.user || {}
  if (token) {
    userStore.login({
      ...user,
      username: user.username || form.username,
      email: user.email || form.email,
      role: user.role || 'user',
      tenant_id: res?.tenant_id ?? res?.data?.tenant_id ?? '',
      tenant_code: joinedCode
    }, token)
    permissionStore.resetMenus()
    router.push('/')
  } else {
    router.push('/login')
  }
}

async function submitOpenTenant () {
  const res = await http.post('/api/tenant/register', {
    name: form.company_name,
    username: form.username,
    email: form.email,
    password: form.password,
    company_name: form.company_name,
    legal_person: form.real_name,
    phone: form.phone,
    license_no: form.license_no,
    address: form.address,
    regulatory_ack: form.regulatory_ack,
    agreement_version: notice.value.agreement_version
  })
  const tenantCode = res?.tenant_code || res?.data?.tenant_code || ''
  ElNotification({
    type: 'success',
    title: '注册成功！',
    message: `您的租户代码：${tenantCode || '—'}，请妥善保存（登录与开通子账号时需要）`,
    duration: 0
  })
  const token = res?.token || res?.data?.token || ''
  if (token) {
    userStore.login({
      id: res?.user_id ?? res?.data?.user_id ?? '',
      username: form.username,
      email: form.email,
      role: 'admin',
      tenant_id: res?.tenant_id ?? res?.data?.tenant_id ?? '',
      tenant_code: tenantCode
    }, token)
    permissionStore.resetMenus()
    router.push('/')
  } else {
    router.push('/login')
  }
}

onMounted(async () => {
  tenantMode.value = await TenantApi.isMultiTenant()
  try {
    const cfgRes = await http.get('/api/public/config', undefined, { _silent: true })
    const cfg = cfgRes?.data ?? cfgRes ?? {}
    cloudUrl.value = cfg.cloud_url || ''
    cloudRegistrationOnly.value = cfg.reg_mode === 'saas' && !cfg.enable_register
  } catch {
    cloudRegistrationOnly.value = false
  }
  try {
    const res = await regulatoryNotice()
    notice.value = res || notice.value
  } catch {
    notice.value = {
      notice: '本平台为软件产品服务方，不参与商户与最终客户之间的具体交易。商户应自行确保其经营活动合法合规，并对使用本平台产生的行为承担全部责任。',
      agreement_version: '',
      required_fields: []
    }
  }
})
</script>

<style scoped>
.register-page {
  min-height: 100vh;
  display: flex;
  align-items: center;
  justify-content: center;
  background: var(--el-bg-color-page);
  padding: 32px 16px;
}
.card { width: 100%; max-width: 620px; }
.head h2 { margin: 0 0 4px; font-size: 20px; }
.sub { margin: 0; color: var(--el-text-color-secondary); font-size: 13px; }
.mb-16 { margin-bottom: 24px; }
.mb-12 { margin-bottom: 12px; }
.mt-12 { margin-top: 12px; }
.notice {
  background: var(--el-fill-color-light);
  border-radius: 6px; padding: 14px 16px;
  line-height: 1.9; font-size: 14px;
  max-height: 260px; overflow: auto;
}
.notice-meta { margin-top: 8px; color: var(--el-text-color-secondary); font-size: 12px; }
.mono { font-family: monospace; }
.actions { margin-top: 20px; display: flex; gap: 10px; align-items: center; }
</style>
