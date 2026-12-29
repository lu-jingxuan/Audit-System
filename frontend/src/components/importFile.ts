export function encodeImportFile(source: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onerror = () => reject(reader.error)
    reader.onload = () => {
      if (typeof reader.result !== 'string') reject(new Error('文件读取失败。'))
      else resolve(reader.result.split(',', 2)[1] ?? '')
    }
    reader.readAsDataURL(source)
  })
}
