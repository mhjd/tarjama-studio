// Called before the existing interpreter fetch. This observer adds no request.
function interpreterHost(value) {
    if (typeof value !== "string" || value.length > 8192) return null;
    const authority = /^https:\/\/([A-Za-z0-9.-]+)(?:\/|$)/.exec(value);
    if (!authority) return null; // no userinfo, explicit port, IP literal or IDN
    const host = authority[1].toLowerCase();
    if (host.length > 253 || /^[0-9.]+$/.test(host)) return null;
    const labels = host.split(".");
    if (labels.length < 2 || labels.some(label => !/^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$/.test(label))) return null;
    try {
        const url = new URL(value);
        if (url.protocol !== "https:" || url.hostname !== host || url.username || url.password || url.port) return null;
    } catch { return null; }
    return host;
}
let observationOnly = false;
function setObservationOnly() { observationOnly = true; }
function interpreterPathClass(value) {
    const text = typeof value === "string" ? value : "";
    const fragmentAt = text.indexOf("#");
    const queryAt = text.indexOf("?");
    const query_present = queryAt !== -1 && (fragmentAt === -1 || queryAt < fragmentAt);
    const fragment_present = fragmentAt !== -1;
    const result = {path_class: "other", grammar_id: "google_bg_js_v1", query_present, fragment_present};
    // Inspect the RAW string. URL() would erase dot segments and encode Unicode.
    if (text.length > 8192 || !/^[\x21-\x7e]+$/.test(text) || /[%\\]/.test(text) ||
        query_present || fragment_present || !/^https:\/\/www\.google\.com(?=\/|$)/.test(text)) return result;
    const path = text.slice("https://www.google.com".length) || "/";
    if (path.includes("//") || path.split("/").some(part => part === "." || part === "..")) return result;
    if (path === "/sorry" || path.startsWith("/sorry/")) result.path_class = "anti_bot";
    else if (/^\/js\/bg\/[A-Za-z0-9_-]{1,256}\.js$/.test(path)) result.path_class = "interpreter_script_candidate";
    return result;
}
function observeInterpreterHost(value) {
    const host = interpreterHost(value);
    if (host) process.stderr.write("TARJAMA_INTERPRETER_HOST=" + JSON.stringify({
        stage: "interpreter_host", schema_version: 2, host, ...interpreterPathClass(value),
    }) + "\n");
    if (observationOnly) throw new Error("Observation complete");
}
module.exports = {interpreterHost, interpreterPathClass, observeInterpreterHost, setObservationOnly};
