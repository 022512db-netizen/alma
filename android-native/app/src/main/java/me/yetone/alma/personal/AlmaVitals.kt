// How Alma feels on the computer right now (/api/alma/vitals): her fatigue,
// which climbs with work and late hours, and the mood she keeps with
// `alma emotion set-base`. Her face shows it when nothing else is going on.
// Port of Personal/AlmaVitals.swift.

package me.yetone.alma.personal

import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import kotlinx.coroutines.delay
import kotlinx.coroutines.isActive
import me.yetone.alma.networking.AlmaApi
import me.yetone.alma.support.JsonValue
import kotlin.coroutines.coroutineContext

data class AlmaVitals(
    val fatigue: Int,
    /** awake, tired, sleepy, sleeping */
    val level: String,
    val mood: String?,
    val energy: Int,
    val valence: Int,
) {
    /** The face for this state, or null for her ordinary self. */
    val face: MascotMood?
        get() {
            // Worn out beats any mood: she can't hide it.
            if (level == "sleeping" || fatigue >= 90) return if (fatigue >= 90) MascotMood.Exhausted else MascotMood.Tired
            if (level == "sleepy") return MascotMood.Tired
            val felt = mood?.let { face(it, valence) }
            // A strong feeling shows over a little tiredness; a calm or bright one doesn't.
            if (felt != null && felt != MascotMood.Relaxed && felt != MascotMood.Happy) return felt
            if (level == "tired" || energy <= 2) return MascotMood.Tired
            return felt
        }

    companion object {
        fun from(j: JsonValue?): AlmaVitals? {
            val level = j?.get("level")?.string ?: return null
            return AlmaVitals(
                fatigue = j["fatigue"]?.int ?: 0,
                level = level,
                mood = j["mood"]?.string,
                energy = j["energy"]?.int ?: 7,
                valence = j["valence"]?.int ?: 7,
            )
        }

        private val words: List<Pair<MascotMood, List<String>>> = listOf(
            MascotMood.Exhausted to listOf("exhaust", "drained", "burn", "worn", "疲惫", "虚脱", "精疲力尽"),
            MascotMood.Tired to listOf("tired", "sleepy", "drowsy", "fatigue", "weary", "困", "累", "乏"),
            MascotMood.Hurt to listOf("hurt", "pain", "sick", "injur", "受伤", "疼", "痛", "病"),
            MascotMood.Wronged to listOf("wronged", "aggrieved", "sulk", "pout", "委屈"),
            MascotMood.Sob to listOf("sad", "down", "upset", "heartbroken", "grief", "cry", "depress", "lonely", "melanchol", "难过", "伤心", "哭", "失落", "沮丧", "孤独"),
            MascotMood.Lewd to listOf("flirt", "horny", "naughty", "lewd", "sexy", "好色", "色色", "撩"),
            MascotMood.Smitten to listOf("smitten", "obsess", "infatuat", "enchant", "着迷", "痴迷"),
            MascotMood.Love to listOf("love", "loving", "affection", "romantic", "tender", "爱", "甜蜜"),
            MascotMood.Like to listOf("fond", "like", "喜欢"),
            MascotMood.Angry to listOf("angry", "annoy", "irritat", "grump", "furious", "mad", "frustrat", "生气", "烦", "恼"),
            MascotMood.Scared to listOf("scared", "afraid", "fear", "terrif", "害怕", "恐惧"),
            MascotMood.Nervous to listOf("nervous", "anxious", "worr", "stress", "tense", "uneasy", "紧张", "焦虑", "担心", "不安"),
            MascotMood.Embarrassed to listOf("embarrass", "awkward", "ashamed", "尴尬"),
            MascotMood.Shy to listOf("shy", "flustered", "bashful", "害羞"),
            MascotMood.Happy to listOf("happy", "excited", "joy", "thrill", "elated", "ecstatic", "开心", "兴奋", "高兴"),
            MascotMood.Relaxed to listOf("calm", "relax", "peace", "content", "chill", "serene", "cozy", "平静", "放松", "惬意", "安静", "踏实"),
        )

        fun face(mood: String, valence: Int): MascotMood? {
            val m = mood.lowercase()
            for ((face, keys) in words) {
                if (keys.none { m.contains(it) }) continue
                // Only deep sadness is tears; a low mood is a pout.
                if (face == MascotMood.Sob && valence > 2) return MascotMood.Wronged
                return face
            }
            return null
        }
    }
}

/** One poll of the computer shared by every face on screen. */
object AlmaVitalsModel {
    var vitals by mutableStateOf<AlmaVitals?>(null)
        private set

    suspend fun refresh(api: AlmaApi?) {
        api ?: return
        val v = try {
            AlmaVitals.from(api.check(api.backend.get("/api/alma/vitals")).json)
        } catch (e: kotlinx.coroutines.CancellationException) {
            throw e
        } catch (_: Throwable) {
            null
        } ?: return
        if (v != vitals) vitals = v
    }

    /** Keeps her state fresh while a face is on screen: her fatigue moves
     *  with the clock, her mood when she changes it. */
    suspend fun watch(api: AlmaApi?) {
        while (coroutineContext.isActive) {
            refresh(api)
            delay(20_000)
        }
    }
}
