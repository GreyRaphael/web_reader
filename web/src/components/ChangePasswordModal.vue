<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { changePassword } from '@/api/client'
import type { SessionResponse } from '@/api/types'
import { iconSvg } from '@/utils/icons'

const props = defineProps<{
  open: boolean
  forced?: boolean
}>()

const emit = defineEmits<{
  close: []
  changed: [session: SessionResponse]
  logout: []
}>()

const currentPassword = ref('')
const newPassword = ref('')
const confirmPassword = ref('')
const showPasswords = ref(false)
const submitting = ref(false)
const errorMessage = ref('')
const successMessage = ref('')
let closeTimer: ReturnType<typeof setTimeout> | null = null

const isVisible = computed(() => props.open || props.forced)

watch(
  isVisible,
  (visible) => {
    if (visible) {
      currentPassword.value = ''
      newPassword.value = ''
      confirmPassword.value = ''
      showPasswords.value = false
      errorMessage.value = ''
      successMessage.value = ''
    }
  },
  { immediate: true },
)

function validate(): string | null {
  if (!currentPassword.value) return '请输入当前密码'
  const newBytes = new TextEncoder().encode(newPassword.value).byteLength
  if (newBytes < 8) return '新密码长度至少需要 8 位字符'
  if (newBytes > 72) return '新密码长度不能超过 72 字节'
  if (newPassword.value === currentPassword.value) {
    return '新密码不能与当前密码相同'
  }
  if (newPassword.value !== confirmPassword.value) {
    return '两次输入的新密码不一致'
  }
  return null
}

async function handleSubmit(): Promise<void> {
  const err = validate()
  if (err) {
    errorMessage.value = err
    return
  }

  submitting.value = true
  errorMessage.value = ''
  successMessage.value = ''
  try {
    const session = await changePassword(currentPassword.value, newPassword.value)
    currentPassword.value = ''
    newPassword.value = ''
    confirmPassword.value = ''
    if (props.forced) {
      emit('changed', session)
    } else {
      successMessage.value = '密码修改成功，请妥善保管新密码'
      emit('changed', session)
      closeTimer = setTimeout(() => {
        emit('close')
      }, 600)
    }
  } catch (error) {
    errorMessage.value = error instanceof Error ? error.message : '修改密码失败，请重试'
  } finally {
    submitting.value = false
  }
}

function handleBackdropClick(): void {
  if (!props.forced && !submitting.value) {
    emit('close')
  }
}

function handleKeydown(event: KeyboardEvent): void {
  if (event.key === 'Escape' && isVisible.value && !props.forced && !submitting.value) {
    event.preventDefault()
    event.stopPropagation()
    emit('close')
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown, true)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', handleKeydown, true)
  if (closeTimer) {
    clearTimeout(closeTimer)
    closeTimer = null
  }
})
</script>

<template>
  <Teleport to="body">
    <div
      v-if="isVisible"
      class="cp-backdrop"
      role="dialog"
      aria-modal="true"
      aria-labelledby="change-pwd-title"
      @click.self="handleBackdropClick"
    >
      <div class="cp-card">
        <div class="cp-header">
          <div class="cp-heading">
            <span
              class="cp-icon"
              :class="{ forced }"
              aria-hidden="true"
              v-html="iconSvg(forced ? 'alert-triangle' : 'key', 19)"
            ></span>
            <div>
              <h2 id="change-pwd-title" class="cp-title">
                {{ forced ? '请立即修改默认密码' : '修改登录密码' }}
              </h2>
              <p class="cp-subtitle">
                {{
                  forced ? '完成改密后即可正常使用全部功能' : '修改后其他设备的登录状态会自动失效'
                }}
              </p>
            </div>
          </div>
          <button
            v-if="!forced"
            type="button"
            class="cp-close-btn"
            aria-label="关闭"
            :disabled="submitting"
            @click="emit('close')"
            v-html="iconSvg('x', 16)"
          ></button>
        </div>

        <div v-if="forced" class="cp-warning" role="note">
          当前账号正在使用默认初始密码，请立即修改以确保安全。
        </div>

        <form class="cp-form" @submit.prevent="handleSubmit">
          <div class="cp-group">
            <label for="cp-current">当前密码</label>
            <div class="cp-input-wrap">
              <input
                id="cp-current"
                v-model="currentPassword"
                :type="showPasswords ? 'text' : 'password'"
                autocomplete="current-password"
                placeholder="请输入当前密码"
                :disabled="submitting"
                autofocus
              />
              <button
                type="button"
                class="cp-eye-btn"
                :aria-label="showPasswords ? '隐藏密码' : '显示密码'"
                @click="showPasswords = !showPasswords"
                v-html="iconSvg(showPasswords ? 'eye-off' : 'eye', 16)"
              ></button>
            </div>
          </div>

          <div class="cp-group">
            <label for="cp-new">新密码</label>
            <input
              id="cp-new"
              v-model="newPassword"
              :type="showPasswords ? 'text' : 'password'"
              autocomplete="new-password"
              placeholder="至少 8 位字符"
              :disabled="submitting"
            />
          </div>

          <div class="cp-group">
            <label for="cp-confirm">确认新密码</label>
            <input
              id="cp-confirm"
              v-model="confirmPassword"
              :type="showPasswords ? 'text' : 'password'"
              autocomplete="new-password"
              placeholder="请再次输入新密码"
              :disabled="submitting"
            />
          </div>

          <p v-if="errorMessage" class="cp-error" role="alert">
            {{ errorMessage }}
          </p>
          <p v-if="successMessage" class="cp-success" role="status">
            {{ successMessage }}
          </p>

          <div class="cp-actions">
            <button
              v-if="forced"
              type="button"
              class="secondary-button cp-action-btn"
              :disabled="submitting"
              @click="emit('logout')"
            >
              退出登录
            </button>
            <button
              v-else
              type="button"
              class="secondary-button cp-action-btn"
              :disabled="submitting"
              @click="emit('close')"
            >
              取消
            </button>
            <button type="submit" class="primary-button cp-action-btn" :disabled="submitting">
              {{ submitting ? '正在保存…' : '确认修改密码' }}
            </button>
          </div>
        </form>
      </div>
    </div>
  </Teleport>
</template>

<style scoped>
.cp-backdrop {
  position: fixed;
  inset: 0;
  z-index: 1000;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: max(16px, env(safe-area-inset-top)) max(16px, env(safe-area-inset-right))
    max(16px, env(safe-area-inset-bottom)) max(16px, env(safe-area-inset-left));
  background: rgb(0 0 0 / 50%);
  backdrop-filter: blur(4px);
}

.cp-card {
  width: 100%;
  max-width: 420px;
  padding: 24px;
  border: 1px solid var(--border);
  border-radius: var(--radius-lg);
  background: var(--surface-raised);
  box-shadow: var(--shadow);
  color: var(--text);
}

.cp-header {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 12px;
}

.cp-heading {
  display: flex;
  align-items: center;
  gap: 12px;
}

.cp-icon {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 40px;
  height: 40px;
  flex-shrink: 0;
  border-radius: var(--radius-md);
  background: var(--accent-soft);
  color: var(--accent-strong);
}

.cp-icon.forced {
  background: #fef3c7;
  color: #92400e;
}

:root[data-theme='night'] .cp-icon.forced {
  background: #422b09;
  color: #fcd34d;
}

.cp-title {
  margin: 0;
  font-size: 17px;
  font-weight: 700;
  color: var(--text);
  line-height: 1.3;
}

.cp-subtitle {
  margin: 2px 0 0;
  font-size: 12px;
  color: var(--text-muted);
}

.cp-close-btn {
  display: flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  flex-shrink: 0;
  border: 0;
  border-radius: var(--radius-xs);
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}

.cp-close-btn:hover:not(:disabled) {
  background: var(--surface-hover);
  color: var(--text);
}

.cp-warning {
  margin-top: 16px;
  padding: 10px 12px;
  border: 1px solid #f59e0b;
  border-radius: var(--radius-sm);
  background: #fffbeb;
  color: #78350f;
  font-size: 13px;
  line-height: 1.5;
}

:root[data-theme='night'] .cp-warning {
  border-color: #92400e;
  background: #2f2008;
  color: #fde68a;
}

.cp-form {
  display: flex;
  flex-direction: column;
  gap: 14px;
  margin-top: 18px;
}

.cp-group {
  display: flex;
  flex-direction: column;
  gap: 6px;
}

.cp-group label {
  font-size: 12px;
  font-weight: 600;
  color: var(--text);
}

.cp-input-wrap {
  position: relative;
  display: flex;
  align-items: center;
}

.cp-group input {
  width: 100%;
  height: 40px;
  padding: 8px 12px;
  border: 1px solid var(--border);
  border-radius: var(--radius-sm);
  background: var(--surface);
  color: var(--text);
  font-size: 14px;
}

.cp-input-wrap input {
  padding-right: 40px;
}

.cp-group input:focus {
  outline: none;
  border-color: var(--accent);
}

.cp-eye-btn {
  position: absolute;
  right: 6px;
  display: flex;
  align-items: center;
  justify-content: center;
  width: 30px;
  height: 30px;
  border: 0;
  border-radius: var(--radius-xs);
  background: transparent;
  color: var(--text-muted);
  cursor: pointer;
}

.cp-eye-btn:hover {
  color: var(--text);
  background: var(--surface-hover);
}

.cp-error,
.cp-success {
  margin: 0;
  padding: 8px 12px;
  border-radius: var(--radius-sm);
  font-size: 12px;
  line-height: 1.4;
}

.cp-error {
  border: 1px solid color-mix(in srgb, var(--danger) 35%, transparent);
  background: var(--danger-soft);
  color: var(--danger);
}

.cp-success {
  border: 1px solid color-mix(in srgb, var(--accent) 35%, transparent);
  background: var(--accent-soft);
  color: var(--accent-strong);
}

.cp-actions {
  display: flex;
  align-items: center;
  justify-content: flex-end;
  gap: 10px;
  margin-top: 4px;
}

.cp-action-btn {
  min-height: 38px;
  padding: 0 16px;
  font-size: 13px;
}

@media (max-width: 480px) {
  .cp-card {
    padding: 20px;
    border-radius: var(--radius-md);
  }

  .cp-group input {
    height: 44px;
    font-size: 16px;
  }

  .cp-action-btn {
    min-height: 42px;
  }
}
</style>
