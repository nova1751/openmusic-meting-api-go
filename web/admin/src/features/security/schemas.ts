import { z } from 'zod'

export const otpCode = z.string().trim().regex(/^\d{6}$/, '请输入 6 位数字验证码')
