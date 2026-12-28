import { failureOf, type DirectoryQuery } from "./query.ts";

/**
 * The same directory query, reporting `lost` when a read shows the directory may have stopped answering since the page
 * found it open. The read still fails as it did; whether the directory is really gone is for a new probe to say.
 *
 * Not reported: a read the page itself abandoned, a refusal that is about the request (an unknown id, an expired
 * token), and a further page, because the results already on screen are still right and the list offers its own retry.
 */
export function watchReads(query: DirectoryQuery, lost: () => void): DirectoryQuery {
  const watch = async <T>(read: Promise<T>, signal?: AbortSignal): Promise<T> => {
    try {
      return await read;
    } catch (error) {
      const failure = failureOf(error);
      if (!signal?.aborted && (failure === "unavailable" || failure === "not_configured")) lost();
      throw error;
    }
  };
  return {
    getInfo: (signal) => query.getInfo(signal),
    search: (filters, pageToken, signal) => {
      const read = query.search(filters, pageToken, signal);
      return pageToken ? read : watch(read, signal);
    },
    getAirport: (sourceId, signal) => watch(query.getAirport(sourceId, signal), signal),
  };
}
