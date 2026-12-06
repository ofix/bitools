#include "../include/transport.h"
#include <curl/curl.h>
#include <stdexcept>
#include <sstream>

namespace bmc
{

    // libcurl 写回调，用于收集响应数据
    static size_t write_callback(void *contents, size_t size, size_t nmemb, void *userp)
    {
        size_t total_size = size * nmemb;
        std::string *response_body = static_cast<std::string *>(userp);
        response_body->append(static_cast<char *>(contents), total_size);
        return total_size;
    }

    HttpClient::HttpClient(int default_timeout_ms, bool insecure)
        : default_timeout_ms_(default_timeout_ms), insecure_(insecure)
    {
        // 全局初始化 libcurl
        curl_global_init(CURL_GLOBAL_DEFAULT);
    }

    Response HttpClient::do_request_sync(const Request &req)
    {
        CURL *curl = curl_easy_init();
        if (!curl)
        {
            throw std::runtime_error("Failed to initialize curl");
        }

        std::string response_body;
        long status_code = 0;

        // 设置 URL
        curl_easy_setopt(curl, CURLOPT_URL, req.url.c_str());

        // 设置请求方法
        if (req.method == "POST")
        {
            curl_easy_setopt(curl, CURLOPT_POST, 1L);
            curl_easy_setopt(curl, CURLOPT_POSTFIELDS, req.body.c_str());
            curl_easy_setopt(curl, CURLOPT_POSTFIELDSIZE, req.body.size());
        }
        else if (req.method == "PUT")
        {
            curl_easy_setopt(curl, CURLOPT_CUSTOMREQUEST, "PUT");
            curl_easy_setopt(curl, CURLOPT_POSTFIELDS, req.body.c_str());
            curl_easy_setopt(curl, CURLOPT_POSTFIELDSIZE, req.body.size());
        }
        else if (req.method == "DELETE")
        {
            curl_easy_setopt(curl, CURLOPT_CUSTOMREQUEST, "DELETE");
        }
        // GET 是默认方法，无需设置

        // 设置超时
        int timeout = req.timeout_ms > 0 ? req.timeout_ms : default_timeout_ms_;
        curl_easy_setopt(curl, CURLOPT_TIMEOUT_MS, timeout);
        curl_easy_setopt(curl, CURLOPT_CONNECTTIMEOUT_MS, timeout);

        // 设置 TLS 选项
        if (insecure_)
        {
            curl_easy_setopt(curl, CURLOPT_SSL_VERIFYPEER, 0L);
            curl_easy_setopt(curl, CURLOPT_SSL_VERIFYHOST, 0L);
        }

        // 设置请求头
        struct curl_slist *headers = nullptr;
        for (const auto &[key, value] : req.headers)
        {
            std::string header = key + ": " + value;
            headers = curl_slist_append(headers, header.c_str());
        }
        if (headers)
        {
            curl_easy_setopt(curl, CURLOPT_HTTPHEADER, headers);
        }

        // 设置响应回调
        curl_easy_setopt(curl, CURLOPT_WRITEFUNCTION, write_callback);
        curl_easy_setopt(curl, CURLOPT_WRITEDATA, &response_body);

        // 执行请求
        CURLcode res = curl_easy_perform(curl);

        // 获取状态码
        curl_easy_getinfo(curl, CURLINFO_RESPONSE_CODE, &status_code);

        // 清理
        if (headers)
        {
            curl_slist_free_all(headers);
        }
        curl_easy_cleanup(curl);

        if (res != CURLE_OK)
        {
            Response error_resp;
            error_resp.status_code = -1;
            error_resp.body = curl_easy_strerror(res);
            return error_resp;
        }

        Response resp;
        resp.status_code = static_cast<int>(status_code);
        resp.body = response_body;
        return resp;
    }

    std::future<Response> HttpClient::do_request(const Request &req)
    {
        return std::async(std::launch::async, [this, req]()
                          { return do_request_sync(req); });
    }

} // namespace bmc