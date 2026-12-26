package com.nowen.video.v2.core.data

import kotlinx.coroutines.runBlocking
import kotlinx.serialization.json.Json
import okhttp3.MediaType.Companion.toMediaType
import okhttp3.OkHttpClient
import okhttp3.Protocol
import okhttp3.Request
import okhttp3.Response
import okhttp3.ResponseBody.Companion.toResponseBody
import okio.Buffer
import org.junit.Assert.assertEquals
import org.junit.Assert.assertNull
import org.junit.Test

class OnlineSubtitlesContractTest {
    @Test
    fun autoSearchOmitsQueryAndManualSearchIgnoresDisplayTitle() = runBlocking {
        val requests = mutableListOf<Request>()
        val repository = repository(requests) { """{"data":null}""" }
        assertEquals(emptyList<Any>(), repository.searchOnlineSubtitles("movie-1", "zh-CN,zh-TW,en", "  ", "显示片名").getOrThrow())
        repository.searchOnlineSubtitles("episode-1", "ja", " S02E03 ", "不应参与搜索").getOrThrow()

        val auto = requests[0].url
        assertEquals("/api/subtitle/movie-1/search", auto.encodedPath)
        assertEquals("zh-CN,zh-TW,en", auto.queryParameter("language"))
        assertNull(auto.queryParameter("query"))
        assertEquals("显示片名", auto.queryParameter("title"))

        val manual = requests[1].url
        assertEquals("/api/subtitle/episode-1/search", manual.encodedPath)
        assertEquals("S02E03", manual.queryParameter("query"))
        assertNull(manual.queryParameter("title"))
    }

    @Test
    fun userConfirmedDownloadUsesTheSameEpisodeAndPreservesSidecarMetadata() = runBlocking {
        val requests = mutableListOf<Request>()
        val repository = repository(requests) {
            """{"message":"ok","data":{"file_path":"/test/Example.zh-CN.srt","file_name":"Example.zh-CN.srt","language":"zh-CN","format":"srt"}}"""
        }
        val sidecar = repository.downloadOnlineSubtitle("episode-1", "fixture-42").getOrThrow().asTrack()
        val request = requests.single()
        assertEquals("POST", request.method)
        assertEquals("/api/subtitle/episode-1/download", request.url.encodedPath)
        val body = Buffer()
        request.body!!.writeTo(body)
        assertEquals("""{"file_id":"fixture-42"}""", body.readUtf8())
        assertEquals("/test/Example.zh-CN.srt", sidecar.sourcePath)
        assertEquals("zh-CN", sidecar.language)
        assertEquals("srt", sidecar.format)
    }

    @Test
    fun automaticDownloadNeverUsesTheManualOverwriteContract() = runBlocking {
        val requests = mutableListOf<Request>()
        val repository = repository(requests) {
            """{"data":{"file_path":"/test/fixture.srt"}}"""
        }
        repository.downloadOnlineSubtitle("episode-1", "exact-version", automatic = true).getOrThrow()
        val body = Buffer()
        requests.single().body!!.writeTo(body)
        assertEquals("""{"file_id":"exact-version","automatic":true}""", body.readUtf8())
    }

    @Test
    fun externalTracksArePreservedWhenTheServerHasNoEmbeddedTracks() = runBlocking {
        val repository = repository(mutableListOf()) {
            """{"data":{"embedded":null,"external":[{"path":"/test/fixture.srt","format":"srt"}]}}"""
        }
        val inventory = repository.subtitles("episode-1").getOrThrow()
        assertEquals("/test/fixture.srt", inventory.external.orEmpty().single().sourcePath)
        assertEquals(0, inventory.embedded.size)
    }

    @Test
    fun sidecarIsReadFreshAfterDownloadingAndDoesNotUseTheOldSubtitleCache() = runBlocking {
        val requests = mutableListOf<Request>()
        val file = "/test/中文 字幕.srt"
        val repository = repository(requests) { "1\n00:00:01,000 --> 00:00:03,000\n最新字幕\n" }
        assertEquals("1\n00:00:01,000 --> 00:00:03,000\n最新字幕\n", repository.fetchFreshSidecar("media-1", file).getOrThrow().decodeToString())
        repository.fetchFreshSidecar("media-1", file).getOrThrow()
        val url = requests[0].url
        assertEquals("/api/subtitle/external", url.encodedPath)
        assertEquals("media-1", url.queryParameter("media_id"))
        assertEquals(file, url.queryParameter("path"))
        assertEquals("raw", url.queryParameter("format"))
        assertEquals("no-cache", requests[0].header("Cache-Control"))
        org.junit.Assert.assertNotEquals(url.queryParameter("revision"), requests[1].url.queryParameter("revision"))
    }

    private fun repository(requests: MutableList<Request>, body: () -> String): CatalogRepository {
        val client = OkHttpClient.Builder().addInterceptor { chain ->
            val request = chain.request()
            requests += request
            Response.Builder()
                .request(request)
                .protocol(Protocol.HTTP_1_1)
                .code(200)
                .message("OK")
                .body(body().toResponseBody("application/json".toMediaType()))
                .build()
        }.build()
        val api = CatalogNetworkModule.catalogApi(client, Json { ignoreUnknownKeys = true })
        return CatalogRepository(api, PlaybackCapabilityProvider())
    }
}
