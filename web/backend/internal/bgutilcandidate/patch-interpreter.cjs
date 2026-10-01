// Fail closed if the pinned upstream source no longer matches this patch.
const fs = require("node:fs");
const file = "/app/server/src/session_manager.ts";
const source = fs.readFileSync(file, "utf8");
const needle = "            const interpreterJSResponse = await potCtx.fetch(\n";
if (source.split(needle).length !== 2) throw new Error("Pinned source mismatch");
const observation = '            require("../interpreter-host.cjs").observeInterpreterHost(\n' +
    '                `https:${privateDoNotAccessOrElseTrustedResourceUrlWrappedValue}`,\n' +
    '            );\n';
fs.writeFileSync(file, source.replace(needle, observation + needle));
