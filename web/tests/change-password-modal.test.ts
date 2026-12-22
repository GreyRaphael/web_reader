import { mount } from '@vue/test-utils'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import * as client from '@/api/client'
import ChangePasswordModal from '@/components/ChangePasswordModal.vue'

vi.mock('@/api/client', () => ({
  changePassword: vi.fn(),
}))

describe('ChangePasswordModal component', () => {
  beforeEach(() => {
    vi.clearAllMocks()
  })

  it('renders forced warning banner without close button and allows logout', async () => {
    const wrapper = mount(ChangePasswordModal, {
      props: { open: true, forced: true },
      global: { stubs: { teleport: true } },
    })

    expect(wrapper.find('.cp-title').text()).toBe('请立即修改默认密码')
    expect(wrapper.find('.cp-warning').exists()).toBe(true)
    expect(wrapper.find('.cp-close-btn').exists()).toBe(false)

    await wrapper.find('.cp-actions .secondary-button').trigger('click')
    expect(wrapper.emitted('logout')).toHaveLength(1)
  })

  it('validates password rules before submitting', async () => {
    const wrapper = mount(ChangePasswordModal, {
      props: { open: true, forced: true },
      global: { stubs: { teleport: true } },
    })

    await wrapper.find('#cp-current').setValue('Admin1984')
    await wrapper.find('#cp-new').setValue('short')
    await wrapper.find('#cp-confirm').setValue('short')
    await wrapper.find('form').trigger('submit.prevent')

    expect(wrapper.find('.cp-error').text()).toBe('新密码长度至少需要 8 位字符')
    expect(client.changePassword).not.toHaveBeenCalled()

    await wrapper.find('#cp-new').setValue('Admin1984')
    await wrapper.find('#cp-confirm').setValue('Admin1984')
    await wrapper.find('form').trigger('submit.prevent')

    expect(wrapper.find('.cp-error').text()).toBe('新密码不能与当前密码相同')
    expect(client.changePassword).not.toHaveBeenCalled()

    await wrapper.find('#cp-new').setValue('NewPassword2026')
    await wrapper.find('#cp-confirm').setValue('Mismatch2026')
    await wrapper.find('form').trigger('submit.prevent')

    expect(wrapper.find('.cp-error').text()).toBe('两次输入的新密码不一致')
    expect(client.changePassword).not.toHaveBeenCalled()
  })

  it('submits valid password change and emits changed event', async () => {
    vi.mocked(client.changePassword).mockResolvedValueOnce({
      authenticated: true,
      username: 'admin',
      mustChangePassword: false,
    })

    const wrapper = mount(ChangePasswordModal, {
      props: { open: true, forced: true },
      global: { stubs: { teleport: true } },
    })

    await wrapper.find('#cp-current').setValue('Admin1984')
    await wrapper.find('#cp-new').setValue('NewPassword2026')
    await wrapper.find('#cp-confirm').setValue('NewPassword2026')
    await wrapper.find('form').trigger('submit.prevent')

    expect(client.changePassword).toHaveBeenCalledWith('Admin1984', 'NewPassword2026')
    expect(wrapper.emitted('changed')).toEqual([
      [{ authenticated: true, username: 'admin', mustChangePassword: false }],
    ])
  })

  it('displays server error when changePassword fails', async () => {
    vi.mocked(client.changePassword).mockRejectedValueOnce(new Error('当前密码不正确'))

    const wrapper = mount(ChangePasswordModal, {
      props: { open: true, forced: false },
      global: { stubs: { teleport: true } },
    })

    await wrapper.find('#cp-current').setValue('WrongPass')
    await wrapper.find('#cp-new').setValue('NewPassword2026')
    await wrapper.find('#cp-confirm').setValue('NewPassword2026')
    await wrapper.find('form').trigger('submit.prevent')

    expect(wrapper.find('.cp-error').text()).toBe('当前密码不正确')
    expect(wrapper.find('.cp-close-btn').exists()).toBe(true)
    await wrapper.find('.cp-close-btn').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
  })
})
