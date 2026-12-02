export interface CertificateStatus {
  available: boolean
  installed: boolean
  expired: boolean
  expiresAt: string
  fingerprint: string
}

export interface CaptureState {
  revision: number
  phase: string
  message: string
  error: string
  token: string
  url: string
  capturedAt: string
  certificate: CertificateStatus
}

interface DesktopAPI {
  GetState(): Promise<CaptureState>
  StartCapture(): Promise<void>
  StopCapture(): Promise<void>
  InstallCertificate(): Promise<void>
  RemoveCertificate(): Promise<void>
  CopyToken(): Promise<void>
  CopyTutorialLink(): Promise<void>
}

declare global {
  interface Window {
    go?: { desktop: { App: DesktopAPI } }
    runtime?: {
      EventsOn(name: string, callback: (state: CaptureState) => void): () => void
    }
  }
}

export const tutorialURL = 'https://open.weixin.qq.com/connect/oauth2/authorize?appid=wx312828c5c278c93c&redirect_uri=https%3A%2F%2Fxhbcs.henau.edu.cn&response_type=code&scope=snsapi_userinfo&state=e2d79c94-b89b-4647-aec5-26a2f1956769&connect_redirect=1#wechat_redirect'

export function desktop(): DesktopAPI {
  if (!window.go?.desktop?.App) throw new Error('请打开 Windows 桌面程序后操作')
  return window.go.desktop.App
}

export function subscribe(callback: (state: CaptureState) => void): () => void {
  return window.runtime?.EventsOn('capture:state', callback) ?? (() => {})
}
