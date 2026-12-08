export namespace devsettings {
	
	export class Capability {
	    setting: string;
	    label: string;
	    choices?: string[];
	    needsApp?: boolean;
	    note?: string;
	
	    static createFrom(source: any = {}) {
	        return new Capability(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.setting = source["setting"];
	        this.label = source["label"];
	        this.choices = source["choices"];
	        this.needsApp = source["needsApp"];
	        this.note = source["note"];
	    }
	}

}

export namespace main {
	
	export class AIConnectionCheck {
	    name: string;
	    ok: boolean;
	    detail: string;
	
	    static createFrom(source: any = {}) {
	        return new AIConnectionCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.ok = source["ok"];
	        this.detail = source["detail"];
	    }
	}
	export class AIConnectionReport {
	    ok: boolean;
	    vision: boolean;
	    visionChecked: boolean;
	    checks: AIConnectionCheck[];
	
	    static createFrom(source: any = {}) {
	        return new AIConnectionReport(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.vision = source["vision"];
	        this.visionChecked = source["visionChecked"];
	        this.checks = this.convertValues(source["checks"], AIConnectionCheck);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AISettings {
	    provider: string;
	    endpoint: string;
	    model: string;
	    keySource: string;
	    keyEnvName: string;
	    vision: boolean;
	    timeout: string;
	    allowRemoteEndpoint: boolean;
	    plainKeyInFile: boolean;
	    base?: AISettings;
	
	    static createFrom(source: any = {}) {
	        return new AISettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.provider = source["provider"];
	        this.endpoint = source["endpoint"];
	        this.model = source["model"];
	        this.keySource = source["keySource"];
	        this.keyEnvName = source["keyEnvName"];
	        this.vision = source["vision"];
	        this.timeout = source["timeout"];
	        this.allowRemoteEndpoint = source["allowRemoteEndpoint"];
	        this.plainKeyInFile = source["plainKeyInFile"];
	        this.base = this.convertValues(source["base"], AISettings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class AttemptNote {
	    attempt: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new AttemptNote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.attempt = source["attempt"];
	        this.error = source["error"];
	    }
	}
	export class ChatLabelParts {
	    prefix: string;
	    model: string;
	    suffix: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatLabelParts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.prefix = source["prefix"];
	        this.model = source["model"];
	        this.suffix = source["suffix"];
	    }
	}
	export class ChatMessage {
	    role: string;
	    content: string;
	
	    static createFrom(source: any = {}) {
	        return new ChatMessage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.role = source["role"];
	        this.content = source["content"];
	    }
	}
	export class ChatResponse {
	    content: string;
	    inputTokens: number;
	    outputTokens: number;
	    costUSD: number;
	    notice?: string;
	    changed?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ChatResponse(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.content = source["content"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.costUSD = source["costUSD"];
	        this.notice = source["notice"];
	        this.changed = source["changed"];
	    }
	}
	export class ConnectionStatus {
	    connected: boolean;
	    deviceId: string;
	    deviceName: string;
	    platform: string;
	    toolsNote?: string;
	    appBuild?: string;
	    versionWarning?: string;
	
	    static createFrom(source: any = {}) {
	        return new ConnectionStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.connected = source["connected"];
	        this.deviceId = source["deviceId"];
	        this.deviceName = source["deviceName"];
	        this.platform = source["platform"];
	        this.toolsNote = source["toolsNote"];
	        this.appBuild = source["appBuild"];
	        this.versionWarning = source["versionWarning"];
	    }
	}
	export class DeviceInfo {
	    id: string;
	    name: string;
	    platform: string;
	    kind: string;
	    state: string;
	    osVersion: string;
	    booted: boolean;
	    transport?: string;
	    model?: string;
	    hint?: string;
	
	    static createFrom(source: any = {}) {
	        return new DeviceInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.name = source["name"];
	        this.platform = source["platform"];
	        this.kind = source["kind"];
	        this.state = source["state"];
	        this.osVersion = source["osVersion"];
	        this.booted = source["booted"];
	        this.transport = source["transport"];
	        this.model = source["model"];
	        this.hint = source["hint"];
	    }
	}
	export class DeviceSettingsInfo {
	    available: boolean;
	    reason?: string;
	    deviceName?: string;
	    platform?: string;
	    app?: string;
	    capabilities?: devsettings.Capability[];
	
	    static createFrom(source: any = {}) {
	        return new DeviceSettingsInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.reason = source["reason"];
	        this.deviceName = source["deviceName"];
	        this.platform = source["platform"];
	        this.app = source["app"];
	        this.capabilities = this.convertValues(source["capabilities"], devsettings.Capability);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class DeviceViewInfo {
	    enabled: boolean;
	    url?: string;
	    token?: string;
	    reason?: string;
	    recordBlock?: string;
	
	    static createFrom(source: any = {}) {
	        return new DeviceViewInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.enabled = source["enabled"];
	        this.url = source["url"];
	        this.token = source["token"];
	        this.reason = source["reason"];
	        this.recordBlock = source["recordBlock"];
	    }
	}
	export class Diagnostic {
	    severity: number;
	    message: string;
	    startLineNumber: number;
	    startColumn: number;
	    endLineNumber: number;
	    endColumn: number;
	
	    static createFrom(source: any = {}) {
	        return new Diagnostic(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.severity = source["severity"];
	        this.message = source["message"];
	        this.startLineNumber = source["startLineNumber"];
	        this.startColumn = source["startColumn"];
	        this.endLineNumber = source["endLineNumber"];
	        this.endColumn = source["endColumn"];
	    }
	}
	export class ExplainNote {
	    test: string;
	    advice: string;
	    file?: string;
	    line?: number;
	
	    static createFrom(source: any = {}) {
	        return new ExplainNote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.test = source["test"];
	        this.advice = source["advice"];
	        this.file = source["file"];
	        this.line = source["line"];
	    }
	}
	export class ExplainOffer {
	    available: boolean;
	    failures: number;
	
	    static createFrom(source: any = {}) {
	        return new ExplainOffer(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.available = source["available"];
	        this.failures = source["failures"];
	    }
	}
	export class ExplainPreview {
	    destination: string;
	    hosted: boolean;
	    failures: number;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new ExplainPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.destination = source["destination"];
	        this.hosted = source["hosted"];
	        this.failures = source["failures"];
	        this.text = source["text"];
	    }
	}
	export class ExplainResult {
	    destination: string;
	    hosted: boolean;
	    notes: ExplainNote[];
	    stopped?: string;
	    omitted?: string;
	
	    static createFrom(source: any = {}) {
	        return new ExplainResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.destination = source["destination"];
	        this.hosted = source["hosted"];
	        this.notes = this.convertValues(source["notes"], ExplainNote);
	        this.stopped = source["stopped"];
	        this.omitted = source["omitted"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class ExplainStepPreview {
	    id: string;
	    destination: string;
	    hosted: boolean;
	    needsConfirm: boolean;
	    step: string;
	    text: string;

	    static createFrom(source: any = {}) {
	        return new ExplainStepPreview(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.destination = source["destination"];
	        this.hosted = source["hosted"];
	        this.needsConfirm = source["needsConfirm"];
	        this.step = source["step"];
	        this.text = source["text"];
	    }
	}
	export class ExplainStepResult {
	    destination: string;
	    hosted: boolean;
	    step: string;
	    advice?: string;
	    stopped?: string;
	    file?: string;
	    line?: number;

	    static createFrom(source: any = {}) {
	        return new ExplainStepResult(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.destination = source["destination"];
	        this.hosted = source["hosted"];
	        this.step = source["step"];
	        this.advice = source["advice"];
	        this.stopped = source["stopped"];
	        this.file = source["file"];
	        this.line = source["line"];
	    }
	}
	export class ExportOutcome {
	    saved: boolean;
	    name?: string;
	    tests: number;
	
	    static createFrom(source: any = {}) {
	        return new ExportOutcome(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.saved = source["saved"];
	        this.name = source["name"];
	        this.tests = source["tests"];
	    }
	}
	export class FileEntry {
	    name: string;
	    path: string;
	    isDir: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FileEntry(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.path = source["path"];
	        this.isDir = source["isDir"];
	    }
	}
	export class GeneratedBlock {
	    line: number;
	    source: string;
	    file: string;
	    dartLine: number;
	
	    static createFrom(source: any = {}) {
	        return new GeneratedBlock(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.line = source["line"];
	        this.source = source["source"];
	        this.file = source["file"];
	        this.dartLine = source["dartLine"];
	    }
	}
	export class GeneratedInfo {
	    generated: boolean;
	    blocks: GeneratedBlock[];
	
	    static createFrom(source: any = {}) {
	        return new GeneratedInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.generated = source["generated"];
	        this.blocks = this.convertValues(source["blocks"], GeneratedBlock);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LintProblem {
	    line: number;
	    warning: boolean;
	    message: string;
	    source: string;
	
	    static createFrom(source: any = {}) {
	        return new LintProblem(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.line = source["line"];
	        this.warning = source["warning"];
	        this.message = source["message"];
	        this.source = source["source"];
	    }
	}
	export class LintProblemsResult {
	    problems: LintProblem[];
	    unavailable?: string;
	    stale?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new LintProblemsResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.problems = this.convertValues(source["problems"], LintProblem);
	        this.unavailable = source["unavailable"];
	        this.stale = source["stale"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class LocalModels {
	    endpoint: string;
	    host: string;
	    models: string[];
	    skipped?: string;
	
	    static createFrom(source: any = {}) {
	        return new LocalModels(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.endpoint = source["endpoint"];
	        this.host = source["host"];
	        this.models = source["models"];
	        this.skipped = source["skipped"];
	    }
	}
	export class NetBody {
	    kind: string;
	    text?: string;
	    size: number;
	    truncated?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NetBody(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.text = source["text"];
	        this.size = source["size"];
	        this.truncated = source["truncated"];
	    }
	}
	export class NetHeader {
	    name: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new NetHeader(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.value = source["value"];
	    }
	}
	export class NetDetail {
	    epoch: string;
	    seeded?: boolean;
	    seq: number;
	    method: string;
	    url: string;
	    status: number;
	    durationMs: number;
	    mocked: boolean;
	    error?: string;
	    requestBytes: number;
	    responseBytes: number;
	    contract?: string;
	    contractNote?: string;
	    requestHeaders: NetHeader[];
	    responseHeaders: NetHeader[];
	    moreRequestHeaders?: number;
	    moreResponseHeaders?: number;
	    requestBody: NetBody;
	    responseBody: NetBody;
	
	    static createFrom(source: any = {}) {
	        return new NetDetail(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.epoch = source["epoch"];
	        this.seeded = source["seeded"];
	        this.seq = source["seq"];
	        this.method = source["method"];
	        this.url = source["url"];
	        this.status = source["status"];
	        this.durationMs = source["durationMs"];
	        this.mocked = source["mocked"];
	        this.error = source["error"];
	        this.requestBytes = source["requestBytes"];
	        this.responseBytes = source["responseBytes"];
	        this.contract = source["contract"];
	        this.contractNote = source["contractNote"];
	        this.requestHeaders = this.convertValues(source["requestHeaders"], NetHeader);
	        this.responseHeaders = this.convertValues(source["responseHeaders"], NetHeader);
	        this.moreRequestHeaders = source["moreRequestHeaders"];
	        this.moreResponseHeaders = source["moreResponseHeaders"];
	        this.requestBody = this.convertValues(source["requestBody"], NetBody);
	        this.responseBody = this.convertValues(source["responseBody"], NetBody);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class NetFilter {
	    since: number;
	    method: string;
	    status: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new NetFilter(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.since = source["since"];
	        this.method = source["method"];
	        this.status = source["status"];
	        this.text = source["text"];
	    }
	}
	
	export class NetRow {
	    seq: number;
	    method: string;
	    url: string;
	    status: number;
	    durationMs: number;
	    mocked: boolean;
	    error?: string;
	    requestBytes: number;
	    responseBytes: number;
	    contract?: string;
	    contractNote?: string;
	
	    static createFrom(source: any = {}) {
	        return new NetRow(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.seq = source["seq"];
	        this.method = source["method"];
	        this.url = source["url"];
	        this.status = source["status"];
	        this.durationMs = source["durationMs"];
	        this.mocked = source["mocked"];
	        this.error = source["error"];
	        this.requestBytes = source["requestBytes"];
	        this.responseBytes = source["responseBytes"];
	        this.contract = source["contract"];
	        this.contractNote = source["contractNote"];
	    }
	}
	export class NetList {
	    epoch: string;
	    latest: number;
	    total: number;
	    shown: number;
	    rows: NetRow[];
	    contractOn?: boolean;
	    seeded?: boolean;
	
	    static createFrom(source: any = {}) {
	        return new NetList(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.epoch = source["epoch"];
	        this.latest = source["latest"];
	        this.total = source["total"];
	        this.shown = source["shown"];
	        this.rows = this.convertValues(source["rows"], NetRow);
	        this.contractOn = source["contractOn"];
	        this.seeded = source["seeded"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class InsertBeforeCheck {
	    ok: boolean;
	    line?: number;
	    text?: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new InsertBeforeCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.line = source["line"];
	        this.text = source["text"];
	        this.reason = source["reason"];
	    }
	}
	export class RegenerateResult {
	    ok: boolean;
	    output: string;
	    message: string;
	
	    static createFrom(source: any = {}) {
	        return new RegenerateResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.output = source["output"];
	        this.message = source["message"];
	    }
	}
	export class ReplaceStepCheck {
	    ok: boolean;
	    line?: number;
	    text?: string;
	    reason?: string;
	
	    static createFrom(source: any = {}) {
	        return new ReplaceStepCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.line = source["line"];
	        this.text = source["text"];
	        this.reason = source["reason"];
	    }
	}
	export class ReplaceLineCheck {
	    ok: boolean;
	    reason: string;
	    line: number;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new ReplaceLineCheck(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.reason = source["reason"];
	        this.line = source["line"];
	        this.text = source["text"];
	    }
	}
	export class RunPlanTest {
	    name: string;
	    line: number;
	    steps: number;
	
	    static createFrom(source: any = {}) {
	        return new RunPlanTest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.line = source["line"];
	        this.steps = source["steps"];
	    }
	}
	export class RunPlan {
	    tests: RunPlanTest[];
	
	    static createFrom(source: any = {}) {
	        return new RunPlan(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.tests = this.convertValues(source["tests"], RunPlanTest);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class RunResult {
	    name: string;
	    file: string;
	    passed: boolean;
	    skipped: boolean;
	    durationMs: number;
	    error?: string;
	    perf?: perf.Metrics[];
	    crash?: string;
	    timedOut?: boolean;
	    timeLimitSeconds?: number;
	    crashHint?: boolean;
	    source?: string;
	    attempts?: number;
	    earlierFailures?: AttemptNote[];
	
	    static createFrom(source: any = {}) {
	        return new RunResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.file = source["file"];
	        this.passed = source["passed"];
	        this.skipped = source["skipped"];
	        this.durationMs = source["durationMs"];
	        this.error = source["error"];
	        this.perf = this.convertValues(source["perf"], perf.Metrics);
	        this.crash = source["crash"];
	        this.timedOut = source["timedOut"];
	        this.timeLimitSeconds = source["timeLimitSeconds"];
	        this.crashHint = source["crashHint"];
	        this.source = source["source"];
	        this.attempts = source["attempts"];
	        this.earlierFailures = this.convertValues(source["earlierFailures"], AttemptNote);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class StepInsertVerdict {
	    ok: boolean;
	    why: string;
	
	    static createFrom(source: any = {}) {
	        return new StepInsertVerdict(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.ok = source["ok"];
	        this.why = source["why"];
	    }
	}
	export class StepTriage {
	    fix?: string;
	    reason: string;
	    replacement?: string;
	
	    static createFrom(source: any = {}) {
	        return new StepTriage(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.fix = source["fix"];
	        this.reason = source["reason"];
	        this.replacement = source["replacement"];
	    }
	}
	export class RunStep {
	    file: string;
	    test: string;
	    line: number;
	    description: string;
	    status: string;
	    durationMs: number;
	    error?: string;
	    triage?: StepTriage;
	    attempt: number;
	    depth: number;
	
	    static createFrom(source: any = {}) {
	        return new RunStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.file = source["file"];
	        this.test = source["test"];
	        this.line = source["line"];
	        this.description = source["description"];
	        this.status = source["status"];
	        this.durationMs = source["durationMs"];
	        this.error = source["error"];
	        this.triage = this.convertValues(source["triage"], StepTriage);
	        this.attempt = source["attempt"];
	        this.depth = source["depth"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class RunState {
	    running: boolean;
	    file?: string;
	    plan: RunPlan;
	    current?: RunStep;
	    steps: RunStep[];
	    results: RunResult[];
	    finished: boolean;
	    error?: string;
	
	    static createFrom(source: any = {}) {
	        return new RunState(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.running = source["running"];
	        this.file = source["file"];
	        this.plan = this.convertValues(source["plan"], RunPlan);
	        this.current = this.convertValues(source["current"], RunStep);
	        this.steps = this.convertValues(source["steps"], RunStep);
	        this.results = this.convertValues(source["results"], RunResult);
	        this.finished = source["finished"];
	        this.error = source["error"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class SaveStepInput {
	    method: string;
	    url: string;
	    headers: SendHeader[];
	    body: string;
	
	    static createFrom(source: any = {}) {
	        return new SaveStepInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.method = source["method"];
	        this.url = source["url"];
	        this.headers = this.convertValues(source["headers"], SendHeader);
	        this.body = source["body"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SavedStep {
	    lines: string[];
	    fill: string[];
	    typed: string[];
	
	    static createFrom(source: any = {}) {
	        return new SavedStep(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.lines = source["lines"];
	        this.fill = source["fill"];
	        this.typed = source["typed"];
	    }
	}
	export class ScreenSelectors {
	    texts: string[];
	    keys: string[];
	    partial: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ScreenSelectors(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.texts = source["texts"];
	        this.keys = source["keys"];
	        this.partial = source["partial"];
	    }
	}
	export class SelectorFix {
	    id: string;
	    suggestion: string;
	    rationale: string;
	    inputTokens: number;
	    outputTokens: number;
	    costUSD: number;
	    destination: string;
	    hosted: boolean;
	    changed: boolean;
	    attempt: number;
	    maxAttempts: number;
	    file?: string;
	    line?: number;
	
	    static createFrom(source: any = {}) {
	        return new SelectorFix(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.suggestion = source["suggestion"];
	        this.rationale = source["rationale"];
	        this.inputTokens = source["inputTokens"];
	        this.outputTokens = source["outputTokens"];
	        this.costUSD = source["costUSD"];
	        this.destination = source["destination"];
	        this.hosted = source["hosted"];
	        this.changed = source["changed"];
	        this.attempt = source["attempt"];
	        this.maxAttempts = source["maxAttempts"];
	        this.file = source["file"];
	        this.line = source["line"];
	    }
	}
	export class SelectorFixAttempts {
	    used: number;
	    max: number;
	
	    static createFrom(source: any = {}) {
	        return new SelectorFixAttempts(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.used = source["used"];
	        this.max = source["max"];
	    }
	}
	export class SelectorFixPreview {
	    id: string;
	    destination: string;
	    hosted: boolean;
	    needsConfirm: boolean;
	    step: string;
	    text: string;
	    attempt: number;
	    maxAttempts: number;
	
	    static createFrom(source: any = {}) {
	        return new SelectorFixPreview(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.destination = source["destination"];
	        this.hosted = source["hosted"];
	        this.needsConfirm = source["needsConfirm"];
	        this.step = source["step"];
	        this.text = source["text"];
	        this.attempt = source["attempt"];
	        this.maxAttempts = source["maxAttempts"];
	    }
	}
	export class SendHeader {
	    name: string;
	    value: string;
	
	    static createFrom(source: any = {}) {
	        return new SendHeader(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.value = source["value"];
	    }
	}
	export class SendHop {
	    from: string;
	    to: string;
	    status: number;
	
	    static createFrom(source: any = {}) {
	        return new SendHop(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.from = source["from"];
	        this.to = source["to"];
	        this.status = source["status"];
	    }
	}
	export class SendInput {
	    method: string;
	    url: string;
	    headers: SendHeader[];
	    body: string;
	
	    static createFrom(source: any = {}) {
	        return new SendInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.method = source["method"];
	        this.url = source["url"];
	        this.headers = this.convertValues(source["headers"], SendHeader);
	        this.body = source["body"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	export class SendResult {
	    sent: string;
	    requestHeaders: NetHeader[];
	    status: number;
	    durationMs: number;
	    url: string;
	    hops: SendHop[];
	    stopped?: SendHop;
	    stoppedHost?: string;
	    responseHeaders: NetHeader[];
	    moreHeaders?: number;
	    responseBody: NetBody;
	    truncated?: boolean;
	    remoteClass: string;
	
	    static createFrom(source: any = {}) {
	        return new SendResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.sent = source["sent"];
	        this.requestHeaders = this.convertValues(source["requestHeaders"], NetHeader);
	        this.status = source["status"];
	        this.durationMs = source["durationMs"];
	        this.url = source["url"];
	        this.hops = this.convertValues(source["hops"], SendHop);
	        this.stopped = this.convertValues(source["stopped"], SendHop);
	        this.stoppedHost = source["stoppedHost"];
	        this.responseHeaders = this.convertValues(source["responseHeaders"], NetHeader);
	        this.moreHeaders = source["moreHeaders"];
	        this.responseBody = this.convertValues(source["responseBody"], NetBody);
	        this.truncated = source["truncated"];
	        this.remoteClass = source["remoteClass"];
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}
	
	export class StudioPrefs {
	    clearDataWithoutAsking: boolean;
	    warning?: string;
	
	    static createFrom(source: any = {}) {
	        return new StudioPrefs(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.clearDataWithoutAsking = source["clearDataWithoutAsking"];
	        this.warning = source["warning"];
	    }
	}
	export class TargetInfo {
	    host: string;
	    label?: string;
	    port: string;
	    key: string;
	    allowed: boolean;
	    addresses: string[];
	    classes: string[];
	    local: boolean;
	    refused?: string;
	
	    static createFrom(source: any = {}) {
	        return new TargetInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.host = source["host"];
	        this.label = source["label"];
	        this.port = source["port"];
	        this.key = source["key"];
	        this.allowed = source["allowed"];
	        this.addresses = source["addresses"];
	        this.classes = source["classes"];
	        this.local = source["local"];
	        this.refused = source["refused"];
	    }
	}
	export class WorkspaceNote {
	    kind: string;
	    text: string;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceNote(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.kind = source["kind"];
	        this.text = source["text"];
	    }
	}
	export class WorkspaceSettings {
	    agentPort: number;
	    defaultsTimeout: string;
	    testTimeout: string;
	    retryFailedTests: number;
	    implicitWait: string;
	    clearDataBeforeEachTest: boolean;
	    iosDeviceId: string;
	    androidDeviceId: string;
	    aiContextRunResults: boolean;
	    aiContextWidgetTree: boolean;
	    environment?: {[key: string]: string};
	    iosDeviceIdProblem?: string;
	    base?: WorkspaceSettings;
	
	    static createFrom(source: any = {}) {
	        return new WorkspaceSettings(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.agentPort = source["agentPort"];
	        this.defaultsTimeout = source["defaultsTimeout"];
	        this.testTimeout = source["testTimeout"];
	        this.retryFailedTests = source["retryFailedTests"];
	        this.implicitWait = source["implicitWait"];
	        this.clearDataBeforeEachTest = source["clearDataBeforeEachTest"];
	        this.iosDeviceId = source["iosDeviceId"];
	        this.androidDeviceId = source["androidDeviceId"];
	        this.aiContextRunResults = source["aiContextRunResults"];
	        this.aiContextWidgetTree = source["aiContextWidgetTree"];
	        this.environment = source["environment"];
	        this.iosDeviceIdProblem = source["iosDeviceIdProblem"];
	        this.base = this.convertValues(source["base"], WorkspaceSettings);
	    }
	
		convertValues(a: any, classs: any, asMap: boolean = false): any {
		    if (!a) {
		        return a;
		    }
		    if (a.slice && a.map) {
		        return (a as any[]).map(elem => this.convertValues(elem, classs));
		    } else if ("object" === typeof a) {
		        if (asMap) {
		            for (const key of Object.keys(a)) {
		                a[key] = new classs(a[key]);
		            }
		            return a;
		        }
		        return new classs(a);
		    }
		    return a;
		}
	}

}

export namespace perf {
	
	export class Metrics {
	    name: string;
	    duration_ms: number;
	    cpu_available: boolean;
	    cpu_avg_pct: number;
	    cpu_peak_pct: number;
	    mem_start_mb: number;
	    mem_peak_mb: number;
	    mem_end_mb: number;
	    mem_growth_mb: number;
	    frames: number;
	    frame_budget_ms?: number;
	    slow_frame_pct: number;
	    frame_p95_ms: number;
	    frame_max_ms: number;
	    build_avg_ms: number;
	    raster_avg_ms: number;
	    window_spans_restart?: boolean;
	    requests: number;
	    data_kb: number;
	    slowest_request_ms: number;
	
	    static createFrom(source: any = {}) {
	        return new Metrics(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.duration_ms = source["duration_ms"];
	        this.cpu_available = source["cpu_available"];
	        this.cpu_avg_pct = source["cpu_avg_pct"];
	        this.cpu_peak_pct = source["cpu_peak_pct"];
	        this.mem_start_mb = source["mem_start_mb"];
	        this.mem_peak_mb = source["mem_peak_mb"];
	        this.mem_end_mb = source["mem_end_mb"];
	        this.mem_growth_mb = source["mem_growth_mb"];
	        this.frames = source["frames"];
	        this.frame_budget_ms = source["frame_budget_ms"];
	        this.slow_frame_pct = source["slow_frame_pct"];
	        this.frame_p95_ms = source["frame_p95_ms"];
	        this.frame_max_ms = source["frame_max_ms"];
	        this.build_avg_ms = source["build_avg_ms"];
	        this.raster_avg_ms = source["raster_avg_ms"];
	        this.window_spans_restart = source["window_spans_restart"];
	        this.requests = source["requests"];
	        this.data_kb = source["data_kb"];
	        this.slowest_request_ms = source["slowest_request_ms"];
	    }
	}

}

