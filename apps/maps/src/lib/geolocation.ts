/** What to tell the visitor when the browser's geolocation fails; never retried or replaced by an IP lookup. */
export function locationErrorMessage(code: number | "unsupported", secure: boolean): string {
  if (code === "unsupported") return "此浏览器不支持定位。";
  if (!secure) return "定位只能在 HTTPS 页面使用，当前页面不是安全连接。";
  switch (code) {
    case 1:
      return "定位被拒绝：请在浏览器的站点设置中允许此网站获取位置，然后重试。";
    case 2:
      return "暂时无法获取位置：请检查设备的定位服务和网络后重试。";
    case 3:
      return "定位超时，请稍后重试。";
    default:
      return "定位失败，请稍后重试。";
  }
}
