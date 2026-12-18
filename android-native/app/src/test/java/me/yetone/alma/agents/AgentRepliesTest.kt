package me.yetone.alma.agents

import org.junit.Assert.assertEquals
import org.junit.Test

class AgentRepliesTest {
    @Test fun chineseOfferAfterACondition() {
        val text = "一点副作用：Mac 上原来只在触控板滚动时才浮出来的滚动条，现在会一直留出 8px 的位置。如果你觉得不齐，我可以把命令框的滚动条单独隐藏，改成右边缘渐隐来提示还有内容。"
        assertEquals(listOf("把命令框的滚动条单独隐藏，改成右边缘渐隐来提示还有内容"), AgentReplies.offers(text))
    }

    @Test fun chineseQuestionForms() {
        assertEquals(listOf("把 Android 也改掉"), AgentReplies.offers("改好了。要不要我顺便把 Android 也改掉？"))
        assertEquals(listOf("跑一遍完整的 UI 测试"), AgentReplies.offers("需要我再跑一遍完整的 UI 测试吗？"))
        assertEquals(listOf("提交这个改动"), AgentReplies.offers("我可以提交这个改动，要不要？"))
    }

    @Test fun englishOffers() {
        assertEquals(listOf("Push it", "Open a pull request"), AgentReplies.offers("Fixed the flaky test. Want me to push it? I can also open a pull request if you like."))
        assertEquals(listOf("Bump the version to 0.4.1446 and tag it"), AgentReplies.offers("Should I bump the version to 0.4.1446 and tag it?"))
    }

    @Test fun reportsAreNotOffers() {
        assertEquals(emptyList<String>(), AgentReplies.offers("我可以确认这个问题已经修好了。"))
        assertEquals(emptyList<String>(), AgentReplies.offers("I can confirm the build passes on mac1."))
        assertEquals(emptyList<String>(), AgentReplies.offers("I can't reproduce it."))
        assertEquals(emptyList<String>(), AgentReplies.offers("All done."))
    }

    @Test fun codeIsSkipped() {
        assertEquals(emptyList<String>(), AgentReplies.offers("Run it:\n```\nif ok? { I can do it }\n```\nThat's all."))
    }

    @Test fun atMostThreeAndSuggestionFirst() {
        val text = "我可以加测试。我可以改文档。我可以发版。我可以回复用户。"
        assertEquals(3, AgentReplies.offers(text).size)
        val chips = AgentReplies.chips("加测试", text)
        assertEquals("加测试", chips.first())
        assertEquals(1, chips.count { it == "加测试" })
    }

    @Test fun markdownIsPlain() {
        val zh = "顺手查到一个小隐患。要不要我顺手把 **TestFlight 的审核备注（补上 DSP 说明）和隐私政策链接**更新进去？这个改动不会重置排队顺序。"
        assertEquals(listOf("把 TestFlight 的审核备注（补上 DSP 说明）和隐私政策链接更新进去"), AgentReplies.offers(zh))
        assertEquals(listOf("Update the README and bump the version to 1.0 1.1"),
            AgentReplies.offers("Want me to update the [README](https://x.dev/r) and *bump* the __version__ to ~~1.0~~ 1.1?"))
        assertEquals(listOf("Rename snake_case_name"), AgentReplies.offers("I can rename snake_case_name for you."))
        assertEquals(listOf("Run the tests"), AgentReplies.chips("Run the **tests**", null))
    }

    @Test fun wordsAloneAreNoOffer() {
        for (t in listOf(
            "这一步不需要我们手动处理，重启后会自动生效。", "需要我们自己配置证书。", "要不要改由你决定。", "从日志里我可以看出问题在缓存。",
            "I could not reproduce it on mac1.", "This means I can drop the old cache.", "I could only find one caller.",
        )) assertEquals(t, emptyList<String>(), AgentReplies.offers(t))
        assertEquals(listOf("把旧接口也删掉"), AgentReplies.offers("你愿意的话我可以把旧接口也删掉。"))
        assertEquals(listOf("Merge it"), AgentReplies.offers("If that looks right, I can merge it."))
    }

    @Test fun writtenReplies() {
        assertEquals(listOf("Run the tests", "Push it", "Open a PR"), AgentReplies.chips("Run the tests", listOf("Push it", "push it", "Open a PR", "Tag it")))
        fun j(s: String) = me.yetone.alma.support.JsonValue.parse(s)
        assertEquals(listOf("Push it"), AgentReplies.answer(j("""{"replies":["Push it"," "],"made":true}""")))
        assertEquals(emptyList<String>(), AgentReplies.answer(j("""{"replies":[],"made":true}""")))
        assertEquals(emptyList<String>(), AgentReplies.answer(j("""{"replies":[],"made":false,"reason":"off"}""")))
        assertEquals(null, AgentReplies.answer(j("""{"replies":[],"made":false,"reason":"no_model"}""")))
    }
}
