// Call a TanStack Start server function on the local dev server, the way the
// app's own client does, and print the status and the decoded result or error.
// serverfn.sh runs this from the repo root; see its --help.
//
// The arguments are data: the name must be a JavaScript identifier, the input
// is parsed as JSON, and the URL must be the local dev server. Nothing in them
// is ever run.
import { readdirSync, readFileSync } from "node:fs";
import { join, relative } from "node:path";
import { pathToFileURL } from "node:url";

const usage = `Call a server function on the dev server and print its decoded result or error.

  serverfn.sh --url URL NAME [INPUT-JSON]

URL is what devserver.sh start prints. NAME is the function's export, as in
'export const NAME = createServerFn(...)' under src/. INPUT-JSON is the value
the client passes as data (leave it out for none).

Exit codes: 0 the function returned a result, 1 it threw, or the server
refused the call or answered with something other than a result, 2 bad
arguments or no such function, 3 something it needs is missing (the app's
TanStack Start packages, the dev server).`;

function fail(code, message) {
	console.error(`serverfn: ${message}`);
	process.exit(code);
}

// parseArgs reads --url URL, NAME and an optional INPUT-JSON, in any order.
function parseArgs(args) {
	let url;
	const rest = [];
	for (let i = 0; i < args.length; i++) {
		if (args[i] === "--url") {
			if (i + 1 >= args.length) fail(2, "--url needs the URL devserver.sh start printed");
			url = args[++i];
		} else {
			rest.push(args[i]);
		}
	}
	if (url === undefined) fail(2, "--url is required: the URL devserver.sh start printed");
	if (rest.length < 1 || rest.length > 2) fail(2, `want NAME and an optional INPUT-JSON, got ${rest.length} arguments (see --help)`);
	const [name, inputText] = rest;
	if (!/^[A-Za-z_$][A-Za-z0-9_$]*$/.test(name)) fail(2, `${JSON.stringify(name)} isn't a function name: use the export's name, like joinTrip`);
	let input;
	if (inputText !== undefined) {
		try {
			input = JSON.parse(inputText);
		} catch (error) {
			fail(2, `INPUT-JSON isn't valid JSON (${error.message}): ${inputText}`);
		}
	}
	return { origin: localOrigin(url), name, input };
}

// localOrigin returns the origin of url, which must be the local dev server:
// http on localhost, 127.0.0.1 or [::1], with no user info.
function localOrigin(url) {
	let parsed;
	try {
		parsed = new URL(url);
	} catch {
		fail(2, `--url ${url} isn't a URL; use the one devserver.sh start printed`);
	}
	if (parsed.protocol !== "http:" || !["localhost", "127.0.0.1", "[::1]"].includes(parsed.hostname) || parsed.username || parsed.password) {
		fail(2, `--url ${url} isn't the local dev server: only http:// on localhost, 127.0.0.1 or [::1], without user info`);
	}
	return parsed.origin;
}

// sourceFiles lists the script files under dir, skipping node_modules and dotfolders.
function sourceFiles(dir) {
	const files = [];
	for (const entry of readdirSync(dir, { withFileTypes: true })) {
		if (entry.name.startsWith(".") || entry.name === "node_modules") continue;
		const path = join(dir, entry.name);
		if (entry.isDirectory()) files.push(...sourceFiles(path));
		else if (/\.[cm]?[jt]sx?$/.test(entry.name)) files.push(path);
	}
	return files;
}

// findServerFn finds 'export const NAME = createServerFn(...)' under src/ and
// returns its file (relative to the repo root, with / separators) and method.
// TanStack's default method is GET.
function findServerFn(name) {
	const definition = new RegExp(`export\\s+const\\s+${name.replace(/\$/g, "\\$")}\\s*=\\s*createServerFn\\s*\\(([^)]*)\\)`);
	const found = [];
	let files;
	try {
		files = sourceFiles("src");
	} catch (error) {
		fail(2, `can't read src/ (${error.message}); run this from the app's root`);
	}
	for (const file of files) {
		const match = definition.exec(readFileSync(file, "utf8"));
		if (match) {
			const method = /method\s*:\s*["'](GET|POST)["']/.exec(match[1])?.[1] ?? "GET";
			found.push({ file: relative(".", file).split("\\").join("/"), method });
		}
	}
	if (found.length === 0) fail(2, `no 'export const ${name} = createServerFn(' under src/`);
	if (found.length > 1) fail(2, `${name} is defined as a server function in more than one file: ${found.map((f) => f.file).join(", ")}`);
	return found[0];
}

// devServerFnId is the id TanStack Start's dev server gives a server function:
// base64url JSON naming its file, as the dev server loads it, and its handler.
function devServerFnId(file, name) {
	const id = { file: `/${file}?tss-serverfn-split`, export: `${name}_createServerFn_handler` };
	return Buffer.from(JSON.stringify(id), "utf8").toString("base64url");
}

// loadSerializer imports seroval and router-core's seroval plugins from the
// app's node_modules, the same copies the app's TanStack Start uses: each is
// resolved the way Node resolves an import from the package that depends on
// it, through @tanstack/<framework>-start, then @tanstack/start-client-core.
// (import.meta.resolve with a parent needs --experimental-import-meta-resolve,
// which serverfn.sh passes.)
async function loadSerializer() {
	const app = pathToFileURL(join(process.cwd(), "package.json")).href;
	const frameworks = ["@tanstack/react-start", "@tanstack/solid-start", "@tanstack/vue-start"];
	let start;
	for (const framework of frameworks) {
		try {
			start = import.meta.resolve(framework, app);
			break;
		} catch (error) {
			if (error.code !== "ERR_MODULE_NOT_FOUND") throw error;
		}
	}
	if (start === undefined) fail(3, `none of ${frameworks.join(", ")} is installed in node_modules. This tool uses the app's own TanStack Start packages; run 'just setup'.`);
	let seroval;
	let routerSsr;
	try {
		const clientCore = import.meta.resolve("@tanstack/start-client-core", start);
		seroval = await import(import.meta.resolve("seroval", clientCore));
		routerSsr = await import(import.meta.resolve("@tanstack/router-core/ssr/client", clientCore));
	} catch (error) {
		fail(3, `can't load seroval and @tanstack/router-core/ssr/client the way ${start} does (${error.message}). This tool uses the app's own TanStack Start packages; run 'just setup'.`);
	}
	return { seroval, plugins: routerSsr.createDefaultSerovalPlugins() };
}

// show turns a decoded value into readable JSON: errors as name and message,
// Maps, Sets and BigInts as plain values, undefined as null.
function show(value) {
	return JSON.stringify(
		value,
		(_key, v) => {
			if (v instanceof Error) return { error: v.name, message: v.message, ...v };
			if (v instanceof Map) return Object.fromEntries(v);
			if (v instanceof Set) return [...v];
			if (typeof v === "bigint") return v.toString();
			return v === undefined ? null : v;
		},
		2,
	);
}

function describeError(error) {
	if (error instanceof Error) return `${error.name}: ${error.message}`;
	if (error?.isNotFound) return `not found (the function threw notFound()) ${show(error)}`;
	return show(error);
}

async function main() {
	const args = process.argv.slice(2);
	if (args.length === 1 && ["-h", "--help", "help"].includes(args[0])) {
		console.log(usage);
		return 0;
	}
	if (args.length === 0) fail(2, usage);
	const { origin, name, input } = parseArgs(args);
	const { file, method } = findServerFn(name);
	const { seroval, plugins } = await loadSerializer();

	let address = `/_serverFn/${devServerFnId(file, name)}`;
	let body;
	if (input !== undefined) {
		const payload = JSON.stringify(await seroval.toJSONAsync({ data: input }, { plugins }));
		if (method === "GET") address += `?payload=${encodeURIComponent(payload)}`;
		else body = payload;
	}
	// The headers the app's client sends. origin and sec-fetch-site pass
	// TanStack Start's same-origin check, which answers 403 without them.
	const headers = {
		origin,
		"sec-fetch-site": "same-origin",
		"x-tsr-serverfn": "true",
		accept: "application/json",
	};
	if (body !== undefined) headers["content-type"] = "application/json";

	console.log(`${method} ${address}`);
	console.log(`  (${name} in ${file}, input ${input === undefined ? "none" : JSON.stringify(input)})`);
	let response;
	try {
		response = await fetch(origin + address, { method, headers, body, redirect: "manual" });
	} catch (error) {
		fail(3, `nothing answered at ${origin} (${error.cause?.code ?? error.message}). Start the dev server: .claude/skills/unslop-verify/bin/devserver.sh start`);
	}
	console.log(`status: ${response.status}`);

	const raw = response.headers.get("x-tss-raw-response");
	const contentType = response.headers.get("content-type") ?? "";
	const text = await response.text();
	if (raw === "true") {
		console.log(`raw response (${contentType}):\n${text}`);
		return response.ok ? 0 : 1;
	}
	if (raw === "thrown") {
		console.log(`error: the function threw a Response (${contentType}):\n${text}`);
		return 1;
	}
	if (response.headers.get("x-tss-serialized") && contentType.includes("application/json")) {
		// A refused call is still HTTP 200: what decides it is whether the
		// decoded body holds a result or an error.
		const decoded = seroval.fromCrossJSON(JSON.parse(text), { refs: new Map(), plugins });
		if ("error" in decoded) {
			console.log(`error: ${describeError(decoded.error)}`);
			return 1;
		}
		console.log(`result: ${show(decoded.result)}`);
		return 0;
	}
	if (response.headers.get("x-tss-serialized")) {
		console.log(`error: can't decode a ${contentType} response (a streamed result); body:\n${text}`);
		return 1;
	}
	if (contentType.includes("application/json")) {
		const json = JSON.parse(text);
		if (json?.isNotFound) {
			console.log(`error: ${describeError(json)}`);
			return 1;
		}
		console.log(`${response.ok ? "result" : "error"}: ${show(json)}`);
		return response.ok ? 0 : 1;
	}
	if (response.status >= 300 && response.status < 400) {
		console.log(`error: redirect to ${response.headers.get("location")}`);
		return 1;
	}
	console.log(`${response.ok ? "body" : "error"} (${contentType || "no content-type"}):\n${text}`);
	return response.ok ? 0 : 1;
}

process.exitCode = await main();
