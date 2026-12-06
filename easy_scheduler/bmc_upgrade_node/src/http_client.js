/**
 * 通用 HTTPS 请求抽象
 * 使用 Node.js 内置 https 模块，支持超时、TLS 配置
 */

const https = require("https");
const http = require("http");
const { URL } = require("url");

class HttpClient {
    /**
     * @param {number} defaultTimeout - 默认超时毫秒
     * @param {boolean} insecure - 是否跳过证书校验
     */
    constructor(defaultTimeout = 3000, insecure = true) {
        this.defaultTimeout = defaultTimeout;
        this.insecure = insecure;
    }

    /**
     * 发起请求
     * @param {Object} req - { method, url, headers, body, timeout }
     * @returns {Promise<{ statusCode: number, body: string }>}
     */
    doRequest(req) {
        return new Promise((resolve, reject) => {
            const url = new URL(req.url);
            const isHttps = url.protocol === "https:";
            const client = isHttps ? https : http;

            const options = {
                method: req.method || "GET",
                hostname: url.hostname,
                port: url.port || (isHttps ? 443 : 80),
                path: url.pathname + url.search,
                headers: req.headers || {},
                timeout: req.timeout || this.defaultTimeout,
                rejectUnauthorized: !this.insecure,
            };

            const request = client.request(options, (res) => {
                let body = "";
                res.on("data", (chunk) => (body += chunk));
                res.on("end", () => {
                    resolve({ statusCode: res.statusCode, body });
                });
            });

            request.on("timeout", () => {
                request.destroy();
                reject(new Error("Request timeout"));
            });

            request.on("error", (err) => reject(err));

            if (req.body) {
                request.write(req.body);
            }
            request.end();
        });
    }
}

module.exports = { HttpClient };
