package br.com.encomendo.app;

import static org.junit.Assert.assertEquals;
import static org.junit.Assert.assertNotNull;
import static org.junit.Assert.assertTrue;

import android.content.Context;
import android.content.Intent;
import android.os.Bundle;
import androidx.test.ext.junit.runners.AndroidJUnit4;
import androidx.test.platform.app.InstrumentationRegistry;
import androidx.test.uiautomator.By;
import androidx.test.uiautomator.BySelector;
import androidx.test.uiautomator.UiDevice;
import androidx.test.uiautomator.UiObject2;
import androidx.test.uiautomator.Until;
import java.io.File;
import java.util.List;
import java.util.regex.Pattern;
import org.junit.Before;
import org.junit.Rule;
import org.junit.Test;
import org.junit.rules.TestWatcher;
import org.junit.runner.Description;
import org.junit.runner.RunWith;

/**
 * ShellSmokeTest drives the installed debug shell the way a person does: it opens the app, signs in
 * on the admin's login page inside the WebView, and checks that "Hoje" opens, with the shell still
 * in front. It proves the pieces a unit test cannot: the WebView loads the admin through
 * `adb reverse`, the locked-down bridge does not break the page, and the session works.
 *
 * <p>The page is read through UiAutomator's accessibility tree. UiAutomator connects as an
 * accessibility service, which makes Chromium's WebView build the tree for web content, so no
 * setting is needed on a stock emulator; if a device lists no web nodes, turn on any accessibility
 * service (Settings, Accessibility) and run again. Web inputs are found by class, in page order
 * (e-mail, then password), because the label of a web input is not a stable node attribute across
 * WebView versions; the visible words ("Entrar", "Hoje") are matched by text or description.
 *
 * <p>The account comes from instrumentation arguments, never from the source: `smokeEmail` and
 * `smokePassword` (required), and `smokeStore`, the store's name, for an account with several
 * stores (the picker). scripts/android-shell-smoke.sh signs up a fresh owner and passes them.
 */
@RunWith(AndroidJUnit4.class)
public class ShellSmokeTest {

    private static final String APP = "br.com.encomendo.app";
    private static final String EDIT_TEXT = "android.widget.EditText";
    private static final String BUTTON = "android.widget.Button";

    // Generous on purpose: the first WebView start on a CI emulator is slow. A deadline, never a sleep.
    private static final long LOAD_MS = 90_000;
    private static final long SIGN_IN_MS = 60_000;
    private static final long SHORT_MS = 10_000;

    private UiDevice device;
    private Context context;

    /** Saves the screen and the accessibility tree when the test fails, so a CI run can be read afterwards. */
    @Rule
    public final TestWatcher evidence = new TestWatcher() {
        @Override
        protected void failed(Throwable error, Description description) {
            try {
                File dir = context.getExternalFilesDir("smoke");
                if (dir == null) {
                    return;
                }
                device.takeScreenshot(new File(dir, "screen.png"));
                device.dumpWindowHierarchy(new File(dir, "hierarchy.xml"));
            } catch (Exception e) {
                // The failure being reported is the test's own; losing the evidence must not replace it.
            }
        }
    };

    @Before
    public void setUp() {
        device = UiDevice.getInstance(InstrumentationRegistry.getInstrumentation());
        context = InstrumentationRegistry.getInstrumentation().getTargetContext();
    }

    @Test
    public void signsInAndOpensHoje() {
        Bundle args = InstrumentationRegistry.getArguments();
        String email = required(args, "smokeEmail");
        String password = required(args, "smokePassword");

        launchShell();

        // The login page: its heading and its button both read "Entrar".
        assertNotNull("the login page did not load; is the stack up and `adb reverse tcp:8080 tcp:8080` set?",
            waitForLabel("Entrar", LOAD_MS));
        List<UiObject2> fields = waitForFields(2);
        fields.get(0).setText(email);
        fields.get(1).setText(password);
        // Found after typing: the page re-renders as the form fills, which makes an earlier node stale.
        UiObject2 submit = device.wait(Until.findObject(By.pkg(APP).clazz(BUTTON).text("Entrar")), SHORT_MS);
        assertNotNull("the Entrar button is not in the accessibility tree", submit);
        submit.click();

        // A session with one store goes straight to Hoje; with several, the picker comes first.
        assertTrue("neither Hoje nor the store picker opened after Entrar",
            device.wait(Until.hasObject(By.pkg(APP).text(Pattern.compile("Hoje|Escolha a loja"))), SIGN_IN_MS));
        if (device.hasObject(By.pkg(APP).text("Escolha a loja"))) {
            chooseStore(required(args, "smokeStore"));
        }

        assertNotNull("Hoje did not open after signing in", waitForLabel("Hoje", SIGN_IN_MS));
        // A link that leaves the app would put another package in front; the navigation policy's own
        // unit tests cover wa.me, so here the shell only has to still be the app in front.
        assertEquals(APP, device.getCurrentPackageName());
    }

    private void launchShell() {
        Intent intent = context.getPackageManager().getLaunchIntentForPackage(APP);
        assertNotNull("the shell is not installed", intent);
        intent.addFlags(Intent.FLAG_ACTIVITY_NEW_TASK | Intent.FLAG_ACTIVITY_CLEAR_TASK);
        context.startActivity(intent);
        assertTrue("the shell did not come to the front",
            device.wait(Until.hasObject(By.pkg(APP).depth(0)), SHORT_MS));
    }

    private void chooseStore(String name) {
        UiObject2 store = device.wait(Until.findObject(By.clazz(BUTTON).text(name)), SHORT_MS);
        assertNotNull("the store picker does not list \"" + name + "\"", store);
        store.click();
    }

    /** waitForLabel waits for a node whose text, or failing that its description, is exactly label. */
    private UiObject2 waitForLabel(String label, long timeoutMs) {
        long deadline = System.currentTimeMillis() + timeoutMs;
        BySelector byText = By.pkg(APP).text(label);
        BySelector byDesc = By.pkg(APP).desc(label);
        while (true) {
            long left = deadline - System.currentTimeMillis();
            UiObject2 found = device.wait(Until.findObject(byText), Math.max(1, Math.min(left, 2_000)));
            if (found == null) {
                found = device.findObject(byDesc);
            }
            if (found != null || left <= 0) {
                return found;
            }
        }
    }

    /** waitForFields waits until the page lists at least count web inputs. */
    private List<UiObject2> waitForFields(int count) {
        long deadline = System.currentTimeMillis() + SHORT_MS;
        BySelector input = By.clazz(EDIT_TEXT).pkg(APP);
        List<UiObject2> fields = device.findObjects(input);
        while (fields.size() < count && System.currentTimeMillis() < deadline) {
            device.wait(Until.hasObject(input), 500);
            fields = device.findObjects(input);
        }
        assertTrue("the login form lists " + fields.size() + " inputs, expected " + count, fields.size() >= count);
        return fields;
    }

    private static String required(Bundle args, String key) {
        String value = args.getString(key);
        assertTrue("instrumentation argument " + key + " is missing (-e " + key + " ...)", value != null && !value.isEmpty());
        return value;
    }
}
