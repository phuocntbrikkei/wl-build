export namespace main {

	export class versionFeatures {
	    khaothiLogin: boolean;

	    static createFrom(source: any = {}) {
	        return new versionFeatures(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.khaothiLogin = source["khaothiLogin"];
	    }
	}
	export class versionStatus {
	    current: string;
	    min: string;
	    latest: string;
	    required: boolean;
	    outdated: boolean;
	    downloadUrl: string;
	    message: string;
	    checkedAt: string;
	    features: versionFeatures;

	    static createFrom(source: any = {}) {
	        return new versionStatus(source);
	    }

	    constructor(source: any = {}) {
	        if ('string' === typeof source) source = JSON.parse(source);
	        this.current = source["current"];
	        this.min = source["min"];
	        this.latest = source["latest"];
	        this.required = source["required"];
	        this.outdated = source["outdated"];
	        this.downloadUrl = source["downloadUrl"];
	        this.message = source["message"];
	        this.checkedAt = source["checkedAt"];
	        this.features = this.convertValues(source["features"], versionFeatures);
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

