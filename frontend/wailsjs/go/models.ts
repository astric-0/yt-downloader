export namespace app {
	
	export class BinaryInfo {
	    name: string;
	    available: boolean;
	    path: string;
	    version: string;
	    installHint: string;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new BinaryInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.name = source["name"];
	        this.available = source["available"];
	        this.path = source["path"];
	        this.version = source["version"];
	        this.installHint = source["installHint"];
	        this.error = source["error"];
	    }
	}
	export class ClipConflictInfo {
	    index: number;
	    start: string;
	    end: string;
	    exists: boolean;
	    path: string;
	    filename: string;
	
	    static createFrom(source: any = {}) {
	        return new ClipConflictInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.start = source["start"];
	        this.end = source["end"];
	        this.exists = source["exists"];
	        this.path = source["path"];
	        this.filename = source["filename"];
	    }
	}
	export class ClipResultDTO {
	    index: number;
	    start: string;
	    end: string;
	    name: string;
	    outputPath: string;
	    success: boolean;
	    skipped: boolean;
	    stopped: boolean;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new ClipResultDTO(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.index = source["index"];
	        this.start = source["start"];
	        this.end = source["end"];
	        this.name = source["name"];
	        this.outputPath = source["outputPath"];
	        this.success = source["success"];
	        this.skipped = source["skipped"];
	        this.stopped = source["stopped"];
	        this.error = source["error"];
	    }
	}
	export class ClipSpecInput {
	    start: string;
	    end: string;
	    name: string;
	    skip: boolean;
	
	    static createFrom(source: any = {}) {
	        return new ClipSpecInput(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.start = source["start"];
	        this.end = source["end"];
	        this.name = source["name"];
	        this.skip = source["skip"];
	    }
	}
	export class ConflictInfo {
	    exists: boolean;
	    path: string;
	    filename: string;
	
	    static createFrom(source: any = {}) {
	        return new ConflictInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.exists = source["exists"];
	        this.path = source["path"];
	        this.filename = source["filename"];
	    }
	}
	export class DepsStatus {
	    allAvailable: boolean;
	    ytdlp: BinaryInfo;
	    ffmpeg: BinaryInfo;
	
	    static createFrom(source: any = {}) {
	        return new DepsStatus(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.allAvailable = source["allAvailable"];
	        this.ytdlp = this.convertValues(source["ytdlp"], BinaryInfo);
	        this.ffmpeg = this.convertValues(source["ffmpeg"], BinaryInfo);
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
	export class FullVideoRequest {
	    url: string;
	    outputDir: string;
	    name: string;
	    videoTitle: string;
	    videoId: string;
	    maxHeight: number;
	    mergeFormat: string;
	    audioOnly: boolean;
	    audioFormat: string;
	    forceOverwrite: boolean;
	
	    static createFrom(source: any = {}) {
	        return new FullVideoRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.outputDir = source["outputDir"];
	        this.name = source["name"];
	        this.videoTitle = source["videoTitle"];
	        this.videoId = source["videoId"];
	        this.maxHeight = source["maxHeight"];
	        this.mergeFormat = source["mergeFormat"];
	        this.audioOnly = source["audioOnly"];
	        this.audioFormat = source["audioFormat"];
	        this.forceOverwrite = source["forceOverwrite"];
	    }
	}
	export class MultiClipRequest {
	    url: string;
	    outputDir: string;
	    title: string;
	    maxHeight: number;
	    mergeFormat: string;
	    duration: number;
	    paddingSeconds: number;
	    forceKeyframes: boolean;
	    audioOnly: boolean;
	    audioFormat: string;
	    maxConcurrency: number;
	    forceOverwrite: boolean;
	    clips: ClipSpecInput[];
	
	    static createFrom(source: any = {}) {
	        return new MultiClipRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.outputDir = source["outputDir"];
	        this.title = source["title"];
	        this.maxHeight = source["maxHeight"];
	        this.mergeFormat = source["mergeFormat"];
	        this.duration = source["duration"];
	        this.paddingSeconds = source["paddingSeconds"];
	        this.forceKeyframes = source["forceKeyframes"];
	        this.audioOnly = source["audioOnly"];
	        this.audioFormat = source["audioFormat"];
	        this.maxConcurrency = source["maxConcurrency"];
	        this.forceOverwrite = source["forceOverwrite"];
	        this.clips = this.convertValues(source["clips"], ClipSpecInput);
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
	export class ThumbnailRequest {
	    url: string;
	    outputDir: string;
	    format: string;
	
	    static createFrom(source: any = {}) {
	        return new ThumbnailRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.url = source["url"];
	        this.outputDir = source["outputDir"];
	        this.format = source["format"];
	    }
	}
	export class ValidationResult {
	    valid: boolean;
	    startSec: number;
	    endSec: number;
	    error: string;
	
	    static createFrom(source: any = {}) {
	        return new ValidationResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.valid = source["valid"];
	        this.startSec = source["startSec"];
	        this.endSec = source["endSec"];
	        this.error = source["error"];
	    }
	}

}

export namespace downloader {
	
	export class Format {
	    format_id: string;
	    ext: string;
	    resolution: string;
	    width: number;
	    height: number;
	    fps: number;
	    vcodec: string;
	    acodec: string;
	    filesize: number;
	    filesize_approx: number;
	
	    static createFrom(source: any = {}) {
	        return new Format(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.format_id = source["format_id"];
	        this.ext = source["ext"];
	        this.resolution = source["resolution"];
	        this.width = source["width"];
	        this.height = source["height"];
	        this.fps = source["fps"];
	        this.vcodec = source["vcodec"];
	        this.acodec = source["acodec"];
	        this.filesize = source["filesize"];
	        this.filesize_approx = source["filesize_approx"];
	    }
	}
	export class ThumbnailResult {
	    outputPath: string;
	    filename: string;
	
	    static createFrom(source: any = {}) {
	        return new ThumbnailResult(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.outputPath = source["outputPath"];
	        this.filename = source["filename"];
	    }
	}
	export class VideoInfo {
	    id: string;
	    title: string;
	    channel: string;
	    uploader: string;
	    duration: number;
	    upload_date: string;
	    webpage_url: string;
	    formats: Format[];
	
	    static createFrom(source: any = {}) {
	        return new VideoInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.id = source["id"];
	        this.title = source["title"];
	        this.channel = source["channel"];
	        this.uploader = source["uploader"];
	        this.duration = source["duration"];
	        this.upload_date = source["upload_date"];
	        this.webpage_url = source["webpage_url"];
	        this.formats = this.convertValues(source["formats"], Format);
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

export namespace updater {
	
	export class ApplyRequest {
	    downloadUrl: string;
	    sha256: string;
	    totalBytes: number;
	
	    static createFrom(source: any = {}) {
	        return new ApplyRequest(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.downloadUrl = source["downloadUrl"];
	        this.sha256 = source["sha256"];
	        this.totalBytes = source["totalBytes"];
	    }
	}
	export class UpdateInfo {
	    currentVersion: string;
	    latestVersion: string;
	    updateAvailable: boolean;
	    releaseName: string;
	    releaseNotes: string;
	    releaseUrl: string;
	    publishedAt: string;
	    assetName: string;
	    assetSize: number;
	    downloadUrl: string;
	    sha256: string;
	
	    static createFrom(source: any = {}) {
	        return new UpdateInfo(source);
	    }
	
	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.currentVersion = source["currentVersion"];
	        this.latestVersion = source["latestVersion"];
	        this.updateAvailable = source["updateAvailable"];
	        this.releaseName = source["releaseName"];
	        this.releaseNotes = source["releaseNotes"];
	        this.releaseUrl = source["releaseUrl"];
	        this.publishedAt = source["publishedAt"];
	        this.assetName = source["assetName"];
	        this.assetSize = source["assetSize"];
	        this.downloadUrl = source["downloadUrl"];
	        this.sha256 = source["sha256"];
	    }
	}

}

