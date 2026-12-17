package ai.opencode.app.avi

import android.Manifest
import android.content.Context
import android.content.pm.PackageManager
import android.media.AudioFormat
import android.media.AudioRecord
import android.media.MediaRecorder
import java.io.ByteArrayOutputStream
import java.nio.ByteBuffer
import java.nio.ByteOrder
import java.util.Base64
import java.util.concurrent.atomic.AtomicBoolean
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.isActive
import kotlinx.coroutines.withContext

private const val SAMPLE_RATE = 16_000
private const val MAX_PCM = 5 * 1024 * 1024 - 44

internal fun wav(pcm: ByteArray): ByteArray {
    require(pcm.size in 2..MAX_PCM && pcm.size % 2 == 0)
    return ByteBuffer.allocate(pcm.size + 44).order(ByteOrder.LITTLE_ENDIAN).apply {
        put("RIFF".encodeToByteArray())
        putInt(36 + pcm.size)
        put("WAVEfmt ".encodeToByteArray())
        putInt(16)
        putShort(1)
        putShort(1)
        putInt(SAMPLE_RATE)
        putInt(SAMPLE_RATE * 2)
        putShort(2)
        putShort(16)
        put("data".encodeToByteArray())
        putInt(pcm.size)
        put(pcm)
    }.array()
}

internal class AviAudio {
    private val stopped = AtomicBoolean()

    fun stop() = stopped.set(true)

    suspend fun record(context: Context): String = withContext(Dispatchers.IO) {
        check(context.checkSelfPermission(Manifest.permission.RECORD_AUDIO) == PackageManager.PERMISSION_GRANTED)
        val channel = AudioFormat.CHANNEL_IN_MONO
        val format = AudioFormat.ENCODING_PCM_16BIT
        val size = AudioRecord.getMinBufferSize(SAMPLE_RATE, channel, format)
        check(size > 0)
        val recorder = AudioRecord(MediaRecorder.AudioSource.MIC, SAMPLE_RATE, channel, format, maxOf(size, 4096))
        val pcm = ByteArrayOutputStream()
        try {
            recorder.startRecording()
            check(recorder.recordingState == AudioRecord.RECORDSTATE_RECORDING)
            val block = ByteArray(2048)
            while (isActive && !stopped.get() && pcm.size() < MAX_PCM) {
                val read = recorder.read(block, 0, minOf(block.size, MAX_PCM - pcm.size()))
                check(read > 0)
                pcm.write(block, 0, read)
            }
        } finally {
            recorder.release()
        }
        Base64.getEncoder().encodeToString(wav(pcm.toByteArray()))
    }
}
