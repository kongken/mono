// Files live in the private file service. A read answers with a short-lived signed address (re-authorized by the
// BFF on every call, never stored); the browser fetches the bytes from it. The request deliberately omits site
// credentials and the referrer: the address itself is the capability.
export async function mediaBlob(media: { url: string; contentType: string }): Promise<Blob> {
  if (!media.url) throw new Error("媒体下载失败，请稍后重试");
  const response = await fetch(media.url, {
    credentials: "omit",
    referrerPolicy: "no-referrer",
  });
  if (!response.ok) throw new Error("媒体下载失败，请稍后重试");
  const blob = await response.blob();
  return blob.type ? blob : new Blob([blob], { type: media.contentType });
}
