#pragma once
#include <string>
#include <map>
#include <vector>
#include <future>

namespace bmc
{

    // 一次 HTTPS 请求的描述
    struct Request
    {
        std::string method;                         // "GET" / "POST"
        std::string url;                            // 完整 URL
        std::map<std::string, std::string> headers; // 请求头
        std::string body;                           // 请求体，GET 可为空
        int timeout_ms = 3000;                      // 超时毫秒
    };

    // 响应结果
    struct Response
    {
        int status_code;
        std::string body;
        bool success() const { return status_code >= 200 && status_code < 300; }
    };

    // 通用 HTTPS 客户端，内部复用连接
    // 使用方式：构造后调用 do_request，返回 future
    class HttpClient
    {
    public:
        HttpClient(int default_timeout_ms = 3000, bool insecure = true);

        // 发起请求，返回异步结果
        std::future<Response> do_request(const Request &req);

        // 同步版本，阻塞等待
        Response do_request_sync(const Request &req);

    private:
        int default_timeout_ms_;
        bool insecure_;
    };

} // namespace bmc