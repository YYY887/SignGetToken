import soundURL from './assets/success.mp3'

let context: AudioContext | undefined
let decoded: Promise<AudioBuffer> | undefined

// Prepare during the Start button's user gesture so delayed playback is allowed.
export async function prepareSuccessSound(): Promise<void> {
  context ??= new AudioContext()
  const current = context
  await current.resume()
  decoded ??= fetch(soundURL)
    .then(response => {
      if (!response.ok) throw new Error('提示音加载失败')
      return response.arrayBuffer()
    })
    .then(data => current.decodeAudioData(data))
  try {
    await decoded
  } catch (error) {
    decoded = undefined
    throw error
  }
}

export async function playSuccessSound(): Promise<void> {
  await prepareSuccessSound()
  if (!context || !decoded) return
  const buffer = await decoded
  const source = context.createBufferSource()
  source.buffer = buffer
  source.connect(context.destination)
  source.onended = () => source.disconnect()
  source.start()
}

export function closeSuccessSound(): void {
  void context?.close()
  context = undefined
  decoded = undefined
}
