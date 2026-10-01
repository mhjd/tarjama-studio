// Dedicated host discovery: never fetch/evaluate the interpreter or mint tokens.
import axios from "./node_modules/axios/index.js";
import { ProxyAgent } from "./node_modules/proxy-agent/dist/index.js";
import observer from "./interpreter-host.cjs";
import { SessionManager } from "./build/session_manager.js";

export async function observeChallenge(fetchChallenge) {
    observer.setObservationOnly();
    const manager = new SessionManager(false, {});
    // This private TypeScript method exists on the pinned compiled class. The
    // real compiled path is covered by synthetic tests; source changes fail build.
    try {
        await manager.getDescrambledChallenge({fetch: fetchChallenge, globalObj: globalThis});
    } catch {
        // No raw errors, challenge, tokens, URLs or response bodies are emitted.
    }
}

const agent = new ProxyAgent({getProxyForUrl: () => "http://127.0.0.1:18080"});
export async function fetchChallenge(url, options = {}) {
    const method = (options.method || "GET").toUpperCase();
    if (!((url === "https://www.youtube.com" && method === "GET") ||
          (url === "https://www.youtube.com/youtubei/v1/att/get?prettyPrint=false" && method === "POST"))) {
        throw new Error("Request outside observation scope");
    }
    const response = await axios({url, method, headers: options.headers, data: options.body,
        httpsAgent: agent, proxy: false, timeout: 8000, maxRedirects: 0,
        maxContentLength: 2 * 1024 * 1024, maxBodyLength: 65536,
        responseType: "text", transformResponse: [value => value]});
    return {text: async () => response.data, json: async () => JSON.parse(response.data)};
}

if (process.argv[1] === new URL(import.meta.url).pathname) {
    if (process.argv.length !== 2) process.exit(1);
    await observeChallenge(fetchChallenge);
    agent.destroy();
}
