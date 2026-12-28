package local.signage

import android.app.Dialog
import android.content.Context
import android.graphics.Color
import android.graphics.Typeface
import android.graphics.drawable.GradientDrawable
import android.graphics.drawable.StateListDrawable
import android.text.InputType
import android.view.Gravity
import android.view.View
import android.view.ViewGroup.LayoutParams.MATCH_PARENT
import android.view.ViewGroup.LayoutParams.WRAP_CONTENT
import android.view.WindowManager
import android.view.inputmethod.EditorInfo
import android.widget.Button
import android.widget.EditText
import android.widget.LinearLayout
import android.widget.ScrollView
import android.widget.TextView
import kotlin.math.roundToInt

private const val PRIMARY = 0xff5155e8.toInt()
private const val INK = 0xff10172c.toInt()
private const val MUTED = 0xff596680.toInt()
private const val BORDER = 0xffd5dae8.toInt()

private fun Context.dp(value: Int) = (value * resources.displayMetrics.density).roundToInt()

private fun Context.rounded(fill: Int, radius: Int, border: Int = fill, width: Int = 1) =
    GradientDrawable().apply {
        setColor(fill)
        cornerRadius = dp(radius).toFloat()
        setStroke(dp(width), border)
    }

private fun Context.action(label: String, primary: Boolean = false) = Button(this).apply {
    text = label
    textSize = 15f
    isAllCaps = false
    minWidth = 0
    minHeight = dp(48)
    setPadding(dp(12), dp(8), dp(12), dp(8))
    setTextColor(if (primary) Color.WHITE else INK)
    background = StateListDrawable().apply {
        addState(intArrayOf(android.R.attr.state_pressed), rounded(if (primary) 0xff383ace.toInt() else 0xffe6e9ff.toInt(), 10))
        addState(intArrayOf(android.R.attr.state_focused), rounded(if (primary) PRIMARY else Color.WHITE, 10, 0xff969eff.toInt(), 3))
        addState(intArrayOf(), if (primary) rounded(PRIMARY, 10) else rounded(Color.WHITE, 10, BORDER))
    }
}

private fun Context.caption(size: Float, color: Int, bold: Boolean = false) = TextView(this).apply {
    textSize = size
    setTextColor(color)
    if (bold) setTypeface(typeface, Typeface.BOLD)
}

internal class PlayerControls(context: Context, onSettings: () -> Unit) : LinearLayout(context) {
    private val title = context.caption(25f, Color.WHITE, true)
    private val hint = context.caption(15f, 0xffc2cce0.toInt())
    private val standby = ScrollView(context)
    private val bar = LinearLayout(context)
    private val settings = context.action("设置", primary = true)
    private val hide = context.action("收起")
    val status = context.caption(14f, Color.WHITE)

    init {
        orientation = VERTICAL
        val message = LinearLayout(context).apply {
            orientation = VERTICAL
            gravity = Gravity.CENTER
            setPadding(context.dp(20), context.dp(24), context.dp(20), context.dp(24))
            title.gravity = Gravity.CENTER
            title.setCompoundDrawablesWithIntrinsicBounds(0, R.drawable.signage_mark, 0, 0)
            title.compoundDrawablePadding = context.dp(18)
            hint.gravity = Gravity.CENTER
            hint.setPadding(0, context.dp(10), 0, 0)
            addView(title)
            addView(hint)
        }
        standby.isFillViewport = true
        standby.addView(message, MATCH_PARENT, WRAP_CONTENT)
        addView(standby, LayoutParams(MATCH_PARENT, 0, 1f))
        bar.apply {
            gravity = Gravity.CENTER_VERTICAL
            setPadding(context.dp(16), context.dp(10), context.dp(16), context.dp(10))
            setBackgroundColor(0xe510172c.toInt())
            status.setPadding(0, 0, context.dp(10), 0)
            addView(status, LayoutParams(0, WRAP_CONTENT, 1f))
            addView(hide, LayoutParams(WRAP_CONTENT, WRAP_CONTENT).apply { marginEnd = context.dp(8) })
            addView(settings, WRAP_CONTENT, WRAP_CONTENT)
        }
        addView(bar, MATCH_PARENT, WRAP_CONTENT)
        settings.setOnClickListener { onSettings() }
        hide.setOnClickListener { toggleBar(false) }
        setOnClickListener { toggleBar(bar.visibility != VISIBLE) }
    }

    fun showMessage(message: String, description: String) {
        isClickable = false
        isFocusable = false
        contentDescription = null
        background = GradientDrawable(GradientDrawable.Orientation.TOP_BOTTOM, intArrayOf(0xff242e58.toInt(), INK))
        title.text = message
        hint.text = description
        standby.visibility = VISIBLE
        bar.visibility = VISIBLE
        hide.visibility = GONE
    }

    fun showMedia() {
        if (standby.visibility == INVISIBLE) return
        setBackgroundColor(Color.TRANSPARENT)
        standby.visibility = INVISIBLE
        hide.visibility = VISIBLE
        isClickable = true
        isFocusable = true
        toggleBar(false)
    }

    private fun toggleBar(show: Boolean) {
        bar.visibility = if (show) VISIBLE else GONE
        contentDescription = if (show) "收起播放信息" else "显示播放信息和设置"
        if (!isInTouchMode) (if (show) settings else this).requestFocus()
    }
}

internal class PairingDialog(context: Context, address: String) :
    Dialog(context, android.R.style.Theme_Material_Light_Dialog_NoActionBar) {
    private val fields = LinearLayout(getContext()).apply {
        orientation = LinearLayout.VERTICAL
        setPadding(context.dp(24), context.dp(24), context.dp(24), context.dp(24))
    }
    val url: EditText
    val code: EditText
    val connect = getContext().action("连接", primary = true)

    init {
        setTitle("连接标牌服务")
        fields.addView(context.caption(22f, INK, true).apply {
            text = "连接标牌服务"
            val mark = context.getDrawable(R.drawable.signage_mark)?.mutate()
            mark?.setBounds(0, 0, context.dp(36), context.dp(36))
            setCompoundDrawablesRelative(mark, null, null, null)
            compoundDrawablePadding = context.dp(12)
        })
        fields.addView(context.caption(14f, MUTED).apply {
            text = "请在「终端管理」中新建终端。配对码 10 分钟内有效。"
            setPadding(0, context.dp(12), 0, 0)
        })
        url = field("服务地址", "https://example.com", InputType.TYPE_TEXT_VARIATION_URI)
        url.setText(address)
        url.imeOptions = EditorInfo.IME_ACTION_NEXT
        code = field("一次性配对码", "输入 16 位配对码", InputType.TYPE_TEXT_VARIATION_PASSWORD)
        code.imeOptions = EditorInfo.IME_ACTION_DONE
        code.setOnEditorActionListener { _, action, _ ->
            if (action != EditorInfo.IME_ACTION_DONE) false
            else {
                if (connect.isEnabled) connect.performClick()
                true
            }
        }
        fields.addView(LinearLayout(getContext()).apply {
            setPadding(0, context.dp(24), 0, 0)
            addView(context.action("取消").apply { setOnClickListener { dismiss() } },
                LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f).apply { marginEnd = context.dp(12) })
            addView(connect, LinearLayout.LayoutParams(0, WRAP_CONTENT, 1f))
        })
        setContentView(ScrollView(getContext()).apply { addView(fields, MATCH_PARENT, WRAP_CONTENT) })
        window?.apply {
            setBackgroundDrawable(context.rounded(Color.WHITE, 18))
            // Keep the floating dialog scrollable above the IME on API 26 and later.
            @Suppress("DEPRECATION")
            setSoftInputMode(WindowManager.LayoutParams.SOFT_INPUT_ADJUST_RESIZE)
            val width = minOf(context.dp(440), context.dp(context.resources.configuration.screenWidthDp - 32))
            setLayout(width, WRAP_CONTENT)
        }
        if (address.isNotBlank()) code.requestFocus()
    }

    private fun field(label: String, example: String, variation: Int): EditText {
        val input = EditText(context).apply {
            id = View.generateViewId()
            hint = example
            textSize = 16f
            inputType = InputType.TYPE_CLASS_TEXT or variation
            setSingleLine()
            setTextColor(INK)
            setHintTextColor(MUTED)
            minHeight = context.dp(48)
            setPadding(context.dp(12), context.dp(10), context.dp(12), context.dp(10))
            background = StateListDrawable().apply {
                addState(intArrayOf(android.R.attr.state_focused), context.rounded(Color.WHITE, 10, PRIMARY, 2))
                addState(intArrayOf(), context.rounded(Color.WHITE, 10, BORDER))
            }
        }
        fields.addView(context.caption(14f, INK, true).apply {
            text = label
            labelFor = input.id
            setPadding(0, context.dp(18), 0, context.dp(6))
        })
        fields.addView(input, MATCH_PARENT, WRAP_CONTENT)
        return input
    }
}
