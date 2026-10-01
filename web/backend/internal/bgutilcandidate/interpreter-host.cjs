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
function observeInterpreterHost(value) {
    const host = interpreterHost(value);
    if (host) process.stderr.write("TARJAMA_INTERPRETER_HOST=" + JSON.stringify({stage: "interpreter_host", host}) + "\n");
    if (observationOnly) throw new Error("Observation complete");
}
module.exports = {interpreterHost, observeInterpreterHost, setObservationOnly};
