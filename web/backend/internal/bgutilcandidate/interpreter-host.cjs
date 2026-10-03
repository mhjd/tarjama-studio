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
        stage: "interpreter_host", schema_version: 4, host, ...interpreterPathClass(value), prefix_family: prefixFamily(value), path_shape: describePath(value),
    }) + "\n");
    if (observationOnly) throw new Error("Observation complete");
}
function describePath(value) {
    const text = typeof value === "string" ? value : "";
    const exact = /^https:\/\/www\.google\.com(?=\/|$|\?|#)/.test(text);
    const path = exact ? text.slice("https://www.google.com".length).split(/[?#]/, 1)[0] || "/" : "";
    const parts = path.split("/").filter(Boolean);
    const prefix = exact && path.startsWith("/js/bg/");
    const suffix = exact && path.endsWith(".js");
    let canonicality = "canonical";
    if (text.length > 8192) canonicality = "too_long";
    else if (!/^[\x21-\x7e]+$/.test(text)) canonicality = "non_ascii_or_space";
    else if (text.includes("%")) canonicality = "encoded";
    else if (text.includes("\\")) canonicality = "backslash";
    else if (text.includes("?") || text.includes("#")) canonicality = "query_or_fragment";
    else if (!exact) canonicality = "authority_mismatch";
    else if (path.includes("//")) canonicality = "repeated_slash";
    else if (path.split("/").some(part => part === "." || part === "..")) canonicality = "dot_segment";
    let length = "unavailable", charset = "unavailable";
    const variablePrefix = prefix ? "/js/bg/" : exact && path.startsWith("/js/th/") ? "/js/th/" : null;
    if (variablePrefix && path.slice(variablePrefix.length).indexOf("/") === -1) {
        const segment = path.slice(variablePrefix.length);
        const variable = suffix ? segment.slice(0, -3) : segment;
        length = !variable.length ? "empty" : variable.length <= 64 ? "1_64" : variable.length <= 256 ? "65_256" : variable.length <= 1024 ? "257_1024" : "over_1024";
        charset = !variable.length ? "empty" : /^[A-Za-z0-9_-]+$/.test(variable) ? "allowed" : "disallowed";
    }
    let reason = canonicality !== "canonical" ? "noncanonical" : "none";
    if (reason === "none") {
        if (path === "/sorry" || path.startsWith("/sorry/")) reason = "anti_bot";
        else if (!prefix) reason = "prefix_mismatch";
        else if (parts.length !== 3) reason = "segment_count";
        else if (!suffix) reason = "suffix_mismatch";
        else if (length === "empty") reason = "variable_empty";
        else if (length === "257_1024" || length === "over_1024") reason = "variable_too_long";
        else if (charset !== "allowed") reason = "variable_charset";
    }
    return {canonicality, authority_exact: exact, prefix_expected: prefix, suffix_js: suffix,
        segment_count: !exact ? "unavailable" : ["zero", "one", "two", "three", "four"][parts.length] || "five_or_more",
        variable_length: length, variable_charset: charset, rejection_reason: reason};
}
function prefixFamily(value) {
    const shape = describePath(value);
    if (shape.canonicality !== "canonical") return "noncanonical";
    const path = value.slice("https://www.google.com".length) || "/";
    if (path === "/sorry" || path.startsWith("/sorry/")) return "anti_bot";
    if (path.startsWith("/js/bg/")) return "google_js_bg";
    if (path.startsWith("/js/th/")) return "google_js_th";
    return "other";
}
module.exports = {prefixFamily, interpreterHost, interpreterPathClass, describePath, observeInterpreterHost, setObservationOnly};
