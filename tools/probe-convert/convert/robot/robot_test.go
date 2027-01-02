package robot

import (
	"os"
	"strings"
	"testing"
)

func TestConvert_BasicTestCase(t *testing.T) {
	robot := `*** Test Cases ***
Login Test
    [Tags]    smoke    critical
    Open Application    http://localhost:4723    platformName=Android
    Click Element    id=loginButton
    Input Text    id=emailField    user@test.com
    Page Should Contain Text    Dashboard
    Capture Page Screenshot
`
	c := New()
	result, err := c.Convert([]byte(robot), "login.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	assertContains(t, result.ProbeCode, `test "Login Test"`)
	assertContains(t, result.ProbeCode, "@smoke")
	assertContains(t, result.ProbeCode, "@critical")
	assertContains(t, result.ProbeCode, "tap on #loginButton")
	assertContains(t, result.ProbeCode, `type "user@test.com" into #emailField`)
	assertContains(t, result.ProbeCode, `see "Dashboard"`)
	assertContains(t, result.ProbeCode, "take a screenshot")
}

func TestConvert_Keywords(t *testing.T) {
	robot := `*** Keywords ***
Login With Credentials
    [Arguments]    ${email}    ${password}
    Click Element    id=emailField
    Input Text    id=emailField    ${email}
    Input Text    id=passField    ${password}
    Click Element    id=loginBtn
`
	c := New()
	result, err := c.Convert([]byte(robot), "keywords.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	assertContains(t, result.ProbeCode, `recipe "login with credentials"`)
	assertContains(t, result.ProbeCode, "tap on #emailField")
	assertContains(t, result.ProbeCode, "<email>")
	assertContains(t, result.ProbeCode, "<password>")
}

func TestConvert_SuiteSetupTeardown(t *testing.T) {
	robot := `*** Settings ***
Suite Setup    Open Application    http://localhost:4723
Suite Teardown    Close Application
`
	c := New()
	result, err := c.Convert([]byte(robot), "setup.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	assertContains(t, result.ProbeCode, "before each")
	assertContains(t, result.ProbeCode, "after each")
}

func TestConvert_WaitAndSleep(t *testing.T) {
	robot := `*** Test Cases ***
Wait Test
    Wait Until Element Is Visible    id=spinner
    Sleep    5s
    Wait Until Page Contains    Ready
`
	c := New()
	result, err := c.Convert([]byte(robot), "wait.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	assertContains(t, result.ProbeCode, "wait until #spinner appears")
	assertContains(t, result.ProbeCode, "wait 5 seconds")
	assertContains(t, result.ProbeCode, `wait until "Ready" appears`)
}

func TestConvert_NegativeAssertions(t *testing.T) {
	robot := `*** Test Cases ***
Visibility Check
    Page Should Not Contain Text    Error
    Element Should Not Be Visible    id=loadingSpinner
`
	c := New()
	result, err := c.Convert([]byte(robot), "neg.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	assertContains(t, result.ProbeCode, `don't see "Error"`)
	assertContains(t, result.ProbeCode, `don't see #loadingSpinner`)
}

func TestConvert_TextLocator(t *testing.T) {
	robot := `*** Test Cases ***
Text Click
    Click Element    text=Sign In
    Click Text    Continue
`
	c := New()
	result, err := c.Convert([]byte(robot), "text.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	assertContains(t, result.ProbeCode, `tap on "Sign In"`)
	assertContains(t, result.ProbeCode, `tap on "Continue"`)
}

func TestConvert_VariableSubstitution(t *testing.T) {
	robot := `*** Test Cases ***
Parameterized
    Input Text    id=email    ${EMAIL}
    Input Text    id=pass    ${PASSWORD}
`
	c := New()
	result, err := c.Convert([]byte(robot), "vars.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	assertContains(t, result.ProbeCode, "<email>")
	assertContains(t, result.ProbeCode, "<password>")
}

func TestConvert_XPathExtractable(t *testing.T) {
	robot := `*** Test Cases ***
XPath Test
    Click Element    xpath=//android.widget.Button[@text="Submit"]
    Click Element    xpath=//View[@content-desc="Settings"]
`
	c := New()
	result, err := c.Convert([]byte(robot), "xpath.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	// Text-extractable xpath → full selector
	assertContains(t, result.ProbeCode, `tap on "Submit"`)
	assertContains(t, result.ProbeCode, `tap on "Settings"`)
}

func TestConvert_XPathNonExtractable(t *testing.T) {
	robot := `*** Test Cases ***
XPath Fallback
    Click Element    xpath=//android.widget.LinearLayout[2]/android.widget.Button
`
	c := New()
	result, err := c.Convert([]byte(robot), "xpath_fallback.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}

	// Non-extractable xpath → comment fallback
	assertContains(t, result.ProbeCode, "# xpath:")
	assertContains(t, result.ProbeCode, "LinearLayout")
}

// The lexer writes every call in lower case, and FlutterProbe 0.36.0 and older match a call only to a recipe with exactly that name. So the
// converter writes recipes in lower case too, and the calls in the converted checkout example name them that way.
func TestConvert_RecipesAndCallsAgreeInCase(t *testing.T) {
	src, err := os.ReadFile("../../examples/robot/checkout.robot")
	if err != nil {
		t.Fatal(err)
	}
	result, err := New().Convert(src, "checkout.robot")
	if err != nil {
		t.Fatalf("convert: %v", err)
	}
	assertContains(t, result.ProbeCode, `recipe "login as user"`)
	assertContains(t, result.ProbeCode, `recipe "add item to cart"`)
	assertContains(t, result.ProbeCode, `login as user with "user@test.com" and "pass123"`)
	assertContains(t, result.ProbeCode, `add item to cart with "Running Shoes"`)
	for _, stale := range []string{`recipe "Login As User"`, `Login As User with`, `Add Item To Cart with`} {
		if strings.Contains(result.ProbeCode, stale) {
			t.Errorf("output still writes %q, which no call can match\n%s", stale, result.ProbeCode)
		}
	}
}

func assertContains(t *testing.T, haystack, needle string) {
	t.Helper()
	if !strings.Contains(haystack, needle) {
		t.Errorf("expected output to contain %q\ngot:\n%s", needle, haystack)
	}
}
