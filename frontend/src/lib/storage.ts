// localStorage có thể ném lỗi khi trình duyệt chặn lưu trữ; khi đó chỉ là không nhớ được lựa chọn.
export function readStorage(key: string): string | null {
  try {
    return window.localStorage.getItem(key)
  } catch {
    return null
  }
}

export function writeStorage(key: string, value: string) {
  try {
    window.localStorage.setItem(key, value)
  } catch {
    // Bỏ qua.
  }
}
